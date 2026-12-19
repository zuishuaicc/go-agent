# Go 零基础速成

不需要你成为 Go 专家，但读完这一章，你应该能看懂本项目 80% 的 Go 代码。**建议把每段示例复制到 `main.go` 实际运行一下。**

## ① Go 程序长什么样

```go
package main

import "fmt"

func main() {
    fmt.Println("Hello, NexusAgent")
}
```

运行方式：新建一个目录，执行 `go mod init demo`，把上面代码存为 `main.go`，然后 `go run .`。

- `package main`：可执行程序入口包；其他包用目录名作为包名（如 `package config`）。
- `import`：引入其他包，未使用会编译报错（Go 对冗余非常严格）。
- `func main()`：程序唯一入口，没有参数、没有返回值。

## ② 变量、类型与结构体

```go
var name string = "Nexus"   // 完整写法
age := 18                   // 短声明，类型自动推断为 int
const MaxIterations = 10    // 常量

type User struct {
    ID       int64  `json:"id"`
    Username string `json:"username"`
    IsAdmin  bool   `json:"is_admin"`
}

u := User{ID: 1, Username: "admin", IsAdmin: true}
fmt.Println(u.Username, u.IsAdmin)
```

**结构体 tag（反引号里的内容）非常重要**：
- `json:"username"` 控制转 JSON 时的字段名（小写开头）；
- `mapstructure:"dsn"` 给 Viper 读 YAML 用；
- `gorm:"column:password_hash"` 给数据库映射用。

小写开头的字段/函数只能包内访问（私有），大写开头才能被其他包访问（公开）。这是 Go 的"可见性"规则。

## ③ 函数、多返回值与错误处理

Go 习惯把错误作为最后一个返回值，而不是抛异常：

```go
func divide(a, b int) (int, error) {
    if b == 0 {
        return 0, fmt.Errorf("b 不能为 0")
    }
    return a / b, nil
}

func main() {
    v, err := divide(10, 2)
    if err != nil {
        fmt.Println("出错了:", err)
        return
    }
    fmt.Println(v)
}
```

项目里的典型写法：

```go
db, err := infra.NewPG(ctx, &cfg.PG)
if err != nil {
    return fmt.Errorf("pg: %w", err) // %w 包装原始错误，保留调用链
}
```

看到满屏 `if err != nil` 不要慌，它只是"出错就提前返回"的固定套路。

## ④ 切片与 map

```go
nums := []int{1, 2, 3}          // 切片（动态数组）
nums = append(nums, 4)

m := map[string]int{"a": 1}     // 哈希表
v, ok := m["b"]                  // ok=false 表示 key 不存在
_ = v
```

项目里 `msgs := []llm.Message{...}`、`map[string]any`（任意类型值）随处可见。

## ⑤ 接口：面向接口编程

接口只描述"能做什么"，不关心"怎么做"：

```go
type Speaker interface {
    Speak() string
}

type Dog struct{}
func (d Dog) Speak() string { return "汪" }

type Cat struct{}
func (c Cat) Speak() string { return "喵" }

func main() {
    animals := []Speaker{Dog{}, Cat{}}
    for _, a := range animals {
        fmt.Println(a.Speak())
    }
}
```

`func (d Dog) Speak()` 中的 `(d Dog)` 叫**方法接收者**——给 `Dog` 类型绑定方法。
只要实现了接口要求的全部方法，就自动满足接口（不需要显式声明 `implements`）。

**在项目里**：
- `llm.Provider` 接口：不同供应商（OpenAI 兼容、未来其他协议）都实现它；
- `tool.Executor` 接口：Agent 只依赖接口，不关心工具具体怎么执行；
- `vector.Store` 接口：底层可以是 Milvus，测试时可以换成内存实现。

好处：换实现不动调用方，测试时也容易用假实现替换。

## ⑥ 指针与 `&` / `*`

```go
func update(u *User) { u.Username = "new" }  // 传指针，能修改原对象
u := &User{Username: "old"}
update(u)
fmt.Println(u.Username) // new
```

项目中 `*config.Config`、`*gorm.DB`、`ctx context.Context` 很常见：大对象传指针避免复制；`&cfg.PG` 取地址。

## ⑦ 并发：goroutine、channel、context

这是 Go 最闪光的点，也是后端高并发和流式输出的基础。

**goroutine**：在函数前加 `go`，就能并发跑：

```go
go func() {
    fmt.Println("我在另一个协程里")
}()
```

**channel**：goroutine 之间传递数据的管道：

```go
ch := make(chan string)
go func() {
    ch <- "hello"        // 发送
}()
msg := <-ch              // 接收（会阻塞直到有值）
close(ch)                // 关闭
```

**for range 读 channel**，直到它被关闭：

```go
for msg := range ch {
    fmt.Println(msg)
}
```

**带缓冲的 channel**：`make(chan Event, 128)`，发送方和接收方速度不一致时先暂存，避免互相卡死。

**context**：用来取消、超时、传值：

```go
ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
defer cancel()

doWork(ctx) // 内部可以 <-ctx.Done() 检测超时/取消
```

> 项目里所有数据库、LLM、工具调用都带 `ctx` 参数，一旦用户关闭浏览器或超时，整条链路自动取消，不会泄露资源。

## ⑧ defer 与错误恢复

```go
func readFile() {
    f, err := os.Open("a.txt")
    if err != nil { return }
    defer f.Close()      // 函数返回前一定执行，常用于清理
    // ...
}
```

`defer` 遵循后进先出（最后一行 defer 先执行）。`recover()` 可以在 `defer` 中捕获 panic 防止进程崩溃（项目里 `api.Recovery()` 中间件就是这么做的）。

## ⑨ 方法、包与测试

- **包**：`internal/` 下的包只能被本项目引用（Go 的 `internal` 规则），适合放业务代码。
- **测试**：文件名 `xxx_test.go`，函数 `func TestXxx(t *testing.T)`，执行 `go test ./...`。
- **导入路径**：本项目模块名是 `github.com/zuishuaicc/go-agent`，所以包 import 长这样：
  ```go
  import "github.com/zuishuaicc/go-agent/internal/config"
  ```

## ⑩ 对照项目：读懂一段 Handler

```go
// GET /healthz
func Healthz() app.HandlerFunc {
    return func(ctx context.Context, c *app.RequestContext) {
        c.JSON(http.StatusOK, map[string]string{"status": "ok"})
    }
}
```

- `app.HandlerFunc` 是 Hertz 框架定义的函数类型：`func(ctx context.Context, c *app.RequestContext)`；
- `c.JSON(...)` 把 map 序列化成 JSON，设置状态码 200。

再看一段 Service + Repo：

```go
func (s *AuthService) Login(ctx context.Context, username, password string) (*security.TokenPair, error) {
    u, err := s.users.GetByUsername(ctx, username)     // 查数据库
    if err != nil {
        if errors.Is(err, gorm.ErrRecordNotFound) {
            return nil, errcode.ErrLoginFailed
        }
        return nil, errcode.ErrInternal.WithCause(err)
    }
    if err := bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(password)); err != nil {
        return nil, errcode.ErrLoginFailed                        // 密码不对
    }
    pair, err := s.jwt.Generate(u.ID, u.Role, u.Username)         // 签发双 Token
    if err != nil {
        return nil, errcode.ErrInternal.WithCause(err)
    }
    if err := s.StoreRefreshToken(ctx, u.ID, pair.RefreshToken, s.jwt.RefreshTTL()); err != nil {
        return nil, errcode.ErrInternal.WithCause(err)
    }
    return pair, nil
}
```

现在你应该能顺着读完：查用户 → `errors.Is` 判断"没找到" → `bcrypt` 校验 → 签发 → 存 Redis。看不懂的 API 名字可以查 [pkg.go.dev](https://pkg.go.dev)，或者直接跳到对应章节。

## 小练习

1. 写一个函数 `Sum(nums ...int) int` 支持任意个整数相加（提示：`...int` 变参）。
2. 写一个生产者 goroutine 往 channel 发 1~5，主协程 `for range` 打印，最后确认 channel 被关闭。
3. 定义一个接口 `Shape`（方法 `Area() float64`），实现矩形和圆形，放到切片里循环求面积。

准备好后进入第一阶段：[工程骨架](/guide/skeleton)。
