// 第 10 章完整可运行示例：切块 -> 向量化 -> 内存向量检索 -> 拼 Prompt。
// 用哈希向量模拟 embedding，避免依赖外部模型；生产项目把 embed 换成真实模型、把 Store 换成 Milvus。
// 运行：go run ./ch10-rag
package main

import (
	"fmt"
	"hash/fnv"
	"math"
	"sort"
	"strings"
)

const vectorDim = 64

type Chunk struct {
	ID     int
	DocID  string
	Text   string
	Vector []float64
}

type Result struct {
	Chunk Chunk
	Score float64
}

// split 按固定 rune 数切块，相邻块保留 overlap 个字符重叠。
func split(text string, size, overlap int) []string {
	rs := []rune(strings.TrimSpace(text))
	if len(rs) == 0 {
		return nil
	}
	if overlap >= size {
		overlap = size / 2
	}
	var chunks []string
	step := size - overlap
	for start := 0; start < len(rs); start += step {
		end := start + size
		if end > len(rs) {
			end = len(rs)
		}
		chunks = append(chunks, string(rs[start:end]))
		if end == len(rs) {
			break
		}
	}
	return chunks
}

// embed 用字符 bigram 哈希到固定维度，作为可离线运行的确定性向量。
func embed(text string) []float64 {
	vec := make([]float64, vectorDim)
	rs := []rune(strings.ToLower(text))
	tokens := make([]string, 0, len(rs))
	if len(rs) == 1 {
		tokens = append(tokens, string(rs[0]))
	}
	for i := 0; i+1 < len(rs); i++ {
		tokens = append(tokens, string(rs[i:i+2]))
	}
	for _, tok := range tokens {
		h := fnv.New64a()
		_, _ = h.Write([]byte(tok))
		vec[h.Sum64()%vectorDim]++
	}
	var norm float64
	for _, v := range vec {
		norm += v * v
	}
	if norm == 0 {
		return vec
	}
	norm = math.Sqrt(norm)
	for i := range vec {
		vec[i] /= norm
	}
	return vec
}

func cosine(a, b []float64) float64 {
	if len(a) != len(b) {
		return 0
	}
	var dot, na, nb float64
	for i := range a {
		dot += a[i] * b[i]
		na += a[i] * a[i]
		nb += b[i] * b[i]
	}
	if na == 0 || nb == 0 {
		return 0
	}
	return dot / (math.Sqrt(na) * math.Sqrt(nb))
}

type Store struct {
	chunks []Chunk
	nextID int
}

func (s *Store) AddDocument(docID, text string, size, overlap int) {
	for _, part := range split(text, size, overlap) {
		s.nextID++
		s.chunks = append(s.chunks, Chunk{
			ID:     s.nextID,
			DocID:  docID,
			Text:   part,
			Vector: embed(part),
		})
	}
}

func (s *Store) Search(query string, topK int) []Result {
	q := embed(query)
	results := make([]Result, 0, len(s.chunks))
	for _, ch := range s.chunks {
		results = append(results, Result{Chunk: ch, Score: cosine(q, ch.Vector)})
	}
	sort.Slice(results, func(i, j int) bool {
		if results[i].Score == results[j].Score {
			return results[i].Chunk.ID < results[j].Chunk.ID
		}
		return results[i].Score > results[j].Score
	})
	if len(results) > topK {
		results = results[:topK]
	}
	return results
}

func buildPrompt(question string, results []Result) string {
	var b strings.Builder
	b.WriteString("你是知识库问答助手，只能根据以下资料回答；资料不足就回答不知道。\n\n")
	for i, r := range results {
		fmt.Fprintf(&b, "[%d] %s\n", i+1, r.Chunk.Text)
	}
	fmt.Fprintf(&b, "\n问题：%s\n", question)
	return b.String()
}

func main() {
	store := &Store{}
	store.AddDocument("doc-1", "Go 的 channel 用来在 goroutine 之间传递数据。带缓冲 channel 可以暂存多个值，避免发送方和接收方步调不一致时互相等待。", 28, 8)
	store.AddDocument("doc-2", "RAG 知识库会先把文档切块，再把文本块向量化并存入向量数据库。查询时先检索相似片段，再把片段拼进提示词交给模型。", 28, 8)

	query := "知识库如何把文档变成可检索的片段？"
	results := store.Search(query, 2)
	fmt.Printf("query: %s\n", query)
	for i, r := range results {
		fmt.Printf("top%d score=%.3f doc=%s text=%s\n", i+1, r.Score, r.Chunk.DocID, string([]rune(r.Chunk.Text)))
	}
	fmt.Println("--- prompt ---")
	fmt.Println(buildPrompt(query, results))
}
