// 第 14 章完整可运行示例：缓冲队列 + Worker 池 + context 取消 + 结构化日志 + 指标。
// 生产项目用 Redis Stream 持久化队列，这里用内存 channel 展示同样的工作模型。
// 运行：go run ./ch14-async-observability
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"go.uber.org/zap"
)

type Job struct {
	ID      int
	TraceID string
	Payload string
}

func handleJob(ctx context.Context, job Job) error {
	select {
	case <-time.After(30 * time.Millisecond): // 模拟 I/O 或模型调用
	case <-ctx.Done():
		return ctx.Err()
	}
	if job.Payload == "bad" {
		return errors.New("simulated failure")
	}
	return nil
}

func main() {
	logger, err := zap.NewProduction()
	if err != nil {
		panic(err)
	}
	defer func() { _ = logger.Sync() }()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	jobs := make(chan Job, 8)
	var processed, failed atomic.Int64
	var wg sync.WaitGroup

	const workerCount = 3
	for i := 1; i <= workerCount; i++ {
		wg.Add(1)
		go func(workerID int) {
			defer wg.Done()
			for job := range jobs {
				start := time.Now()
				err := handleJob(ctx, job)
				if err != nil {
					failed.Add(1)
					logger.Error("job failed",
						zap.String("trace_id", job.TraceID),
						zap.Int("job_id", job.ID),
						zap.Int("worker", workerID),
						zap.Error(err),
					)
					continue
				}
				processed.Add(1)
				logger.Info("job done",
					zap.String("trace_id", job.TraceID),
					zap.Int("job_id", job.ID),
					zap.Int("worker", workerID),
					zap.Duration("elapsed", time.Since(start)),
				)
			}
		}(i)
	}

	// 生产者：放入 6 个任务，其中第 4 个会失败。
	for i := 1; i <= 6; i++ {
		payload := "ok"
		if i == 4 {
			payload = "bad"
		}
		jobs <- Job{ID: i, TraceID: fmt.Sprintf("trace-%03d", i), Payload: payload}
	}
	close(jobs) // 不再生产，worker 读完 channel 后自动退出
	wg.Wait()

	logger.Info("worker pool stopped",
		zap.Int64("processed", processed.Load()),
		zap.Int64("failed", failed.Load()),
	)
	fmt.Printf("summary: processed=%d failed=%d\n", processed.Load(), failed.Load())
}
