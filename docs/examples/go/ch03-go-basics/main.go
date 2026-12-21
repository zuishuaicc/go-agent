// 第 3 章完整可运行示例：覆盖 Go 最核心的语法与并发模型。
// 运行：go run ./ch03-go-basics
package main

import (
	"context"
	"fmt"
	"sync"
	"time"
)

type User struct {
	Name string
	Age  int
}

// 指针接收者：修改的是原对象。
func (u *User) Birthdays(n int) {
	u.Age += n
}

type Shape interface {
	Area() float64
}

type Rect struct{ W, H float64 }

func (r Rect) Area() float64 { return r.W * r.H }

// 命名返回值 + defer recover：把 panic 转成普通 error。
func safeDivide(a, b int) (result int, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("recovered: %v", r)
		}
	}()
	return a / b, nil
}

func main() {
	// 1. 结构体、方法、指针 vs 值
	u := User{Name: "Alice", Age: 18}
	u.Birthdays(1)
	fmt.Printf("user=%+v\n", u)

	// 2. slice / map 必须初始化后才能写
	nums := make([]int, 0, 3)
	nums = append(nums, 1, 2, 3)
	scores := make(map[string]int)
	scores["go"] = 100
	fmt.Printf("slice len=%d cap=%d values=%v score=%d\n", len(nums), cap(nums), nums, scores["go"])

	// 3. goroutine + 带缓冲 channel + 关闭
	ch := make(chan string, 3)
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		defer close(ch) // 发送方负责关闭
		for _, v := range []string{"a", "b", "c"} {
			ch <- v
		}
	}()
	wg.Wait()
	got := ""
	for v := range ch {
		got += v
	}
	fmt.Println("channel:", got)

	// 4. context 超时 + select
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	select {
	case <-time.After(200 * time.Millisecond):
		fmt.Println("work finished")
	case <-ctx.Done():
		fmt.Println("context:", ctx.Err())
	}

	// 5. panic / recover
	r, err := safeDivide(10, 0)
	fmt.Printf("divide result=%d err=%v\n", r, err)

	// 6. 接口与多态
	var s Shape = Rect{W: 2, H: 3}
	fmt.Printf("rect area=%.1f\n", s.Area())
}
