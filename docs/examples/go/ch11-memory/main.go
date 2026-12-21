// 第 11 章完整可运行示例：短期记忆（窗口 + 摘要）与长期记忆（事实抽取 + 召回）。
// 运行：go run ./ch11-memory
package main

import (
	"fmt"
	"strings"
)

type Message struct {
	Role    string
	Content string
}

// ShortTerm 只保留最近 maxMessages 条消息，被挤出去的旧消息合并进 summary。
type ShortTerm struct {
	maxMessages int
	messages    []Message
	summary     string
}

func NewShortTerm(maxMessages int) *ShortTerm {
	return &ShortTerm{maxMessages: maxMessages}
}

func (s *ShortTerm) Add(msg Message) {
	s.messages = append(s.messages, msg)
	for len(s.messages) > s.maxMessages {
		old := s.messages[0]
		s.messages = s.messages[1:]
		line := fmt.Sprintf("%s: %s; ", old.Role, truncate(old.Content, 24))
		s.summary += line
	}
}

func (s *ShortTerm) Context() []Message {
	out := make([]Message, 0, len(s.messages)+1)
	if s.summary != "" {
		out = append(out, Message{Role: "system", Content: "早期对话摘要：" + s.summary})
	}
	out = append(out, s.messages...)
	return out
}

type Fact struct {
	UserID   string
	Category string
	Content  string
}

// LongTerm 教学用内存实现；生产项目把事实向量化后存 PostgreSQL + Milvus，并按 user_id 过滤。
type LongTerm struct {
	facts []Fact
}

func (l *LongTerm) Extract(userID, text string) []Fact {
	added := make([]Fact, 0)
	add := func(category, content string) {
		f := Fact{UserID: userID, Category: category, Content: content}
		for _, old := range l.facts {
			if old == f {
				return
			}
		}
		l.facts = append(l.facts, f)
		added = append(added, f)
	}

	if i := strings.Index(text, "我叫"); i >= 0 {
		name := strings.Trim(text[i+len("我叫"):], "，,。.！! ")
		if name != "" {
			add("profile", "用户的名字是"+firstClause(name))
		}
	}
	if i := strings.Index(text, "我喜欢"); i >= 0 {
		like := strings.Trim(text[i+len("我喜欢"):], "，,。.！! ")
		if like != "" {
			add("preference", "用户喜欢"+firstClause(like))
		}
	}
	return added
}

func (l *LongTerm) Recall(userID, query string, topK int) []Fact {
	type scored struct {
		fact  Fact
		score int
	}
	var all []scored
	for _, f := range l.facts {
		if f.UserID != userID {
			continue
		}
		score := overlap(f.Content, query)
		if score > 0 {
			all = append(all, scored{fact: f, score: score})
		}
	}
	for i := 0; i < len(all); i++ {
		for j := i + 1; j < len(all); j++ {
			if all[j].score > all[i].score {
				all[i], all[j] = all[j], all[i]
			}
		}
	}
	if len(all) > topK {
		all = all[:topK]
	}
	out := make([]Fact, 0, len(all))
	for _, s := range all {
		out = append(out, s.fact)
	}
	return out
}

// firstClause 取到第一个句末标点为止，保留中间空格（例如“用 Go 写后端”）。
func firstClause(s string) string {
	fields := strings.FieldsFunc(s, func(r rune) bool {
		return r == '，' || r == ',' || r == '。' || r == '.' || r == '！' || r == '!'
	})
	if len(fields) == 0 {
		return truncate(s, 20)
	}
	return truncate(fields[0], 20)
}

func overlap(a, b string) int {
	set := make(map[string]bool)
	ra := []rune(strings.ToLower(a))
	for i := 0; i+1 < len(ra); i++ {
		set[string(ra[i:i+2])] = true
	}
	rb := []rune(strings.ToLower(b))
	count := 0
	for i := 0; i+1 < len(rb); i++ {
		if set[string(rb[i:i+2])] {
			count++
		}
	}
	return count
}

func truncate(s string, n int) string {
	rs := []rune(s)
	if len(rs) <= n {
		return s
	}
	return string(rs[:n]) + "..."
}

func main() {
	const userID = "u-1"
	short := NewShortTerm(4)
	long := &LongTerm{}

	conversation := []Message{
		{Role: "user", Content: "我叫小明，我喜欢用 Go 写后端。"},
		{Role: "assistant", Content: "你好小明，Go 很适合写后端服务。"},
		{Role: "user", Content: "我在深圳工作。"},
		{Role: "assistant", Content: "知道了，深圳的互联网氛围很好。"},
		{Role: "user", Content: "周末想写点开源项目。"},
	}

	for _, msg := range conversation {
		short.Add(msg)
		if msg.Role == "user" {
			for _, f := range long.Extract(userID, msg.Content) {
				fmt.Printf("long-term saved: [%s] %s\n", f.Category, f.Content)
			}
		}
	}

	fmt.Println("--- short-term context ---")
	for _, m := range short.Context() {
		fmt.Printf("%s: %s\n", m.Role, truncate(m.Content, 50))
	}

	fmt.Println("--- long-term recall: query='Go' ---")
	for _, f := range long.Recall(userID, "Go", 3) {
		fmt.Printf("[%s] %s\n", f.Category, f.Content)
	}
}
