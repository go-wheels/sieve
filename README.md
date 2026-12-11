# Sieve

Sieve 是一个 Go 拼图滑块验证码库，可嵌入普通网页或 React 表单。用户完成拼图后获得一次性凭证。以登录为例，只有凭证有效且用途为 `login` 时，Sieve 才会把请求交给你的登录处理函数。

## 运行示例

在仓库根目录运行以下命令。示例已内嵌前端资源，只需 Go 1.26 或更高版本。

```sh
go run ./examples/demo
```

打开 [HTML 示例](http://127.0.0.1:8080/) 或 [React 示例](http://127.0.0.1:8080/react.html)，将拼块拖到缺口后松开，再点击「模拟登录」。也可以用 Tab 聚焦滑块，按左右方向键移动，按 Enter 确认。

## 接入 Go 后端

在业务项目的模块目录中运行以下命令安装 Sieve。

```sh
go get github.com/go-wheels/sieve
```

以下示例将验证码挂在 `/api/sieve`，用它保护已有的 `POST /login`。

### net/http

```go
import (
    "net/http"

    "github.com/go-wheels/sieve"
    "github.com/go-wheels/sieve/adapters/sievehttp"
)

func register(mux *http.ServeMux, login http.HandlerFunc) {
    captcha := sievehttp.Mount(mux, "/api/sieve", sieve.New())
    mux.HandleFunc("POST /login", captcha.ProtectFunc("login", login))
}
```

如果登录处理器是 `http.Handler`，使用 `mux.Handle("POST /login", captcha.Protect("login", login))`。

### Echo v5

导入 `github.com/go-wheels/sieve` 和 `github.com/go-wheels/sieve/adapters/sieveecho`，在现有路由上添加中间件。

```go
captcha := sieveecho.Mount(e, "/api/sieve", sieve.New())
e.POST("/login", login, captcha.Require("login"))
```

`Mount` 也接受 `*echo.Group`。例如已有 `api := e.Group("/api")` 时，使用 `sieveecho.Mount(api, "/sieve", service)` 即可得到相同的验证码路径。

## 接入前端

前端的挂载路径和用途名须与后端一致。生产页面使用 HTTPS，本地开发可使用 `localhost` 或 `127.0.0.1`。

**普通网页**可以直接加载 Go 服务提供的脚本。验证通过时保存凭证，换题时清空凭证。[HTML 表单示例](web/html-demo.js)

```html
<div id="captcha"></div>
<script src="/api/sieve/widget.js"></script>
<script>
  const client = Sieve.createClient("/api/sieve", "login");
  let token = "";
  const widget = Sieve.mount(document.getElementById("captcha"), {
    ...client,
    onSuccess(value) { token = value; },
    onReset() { token = ""; }
  });
</script>
```

**React 项目**使用 `sieve-react` 导出的 `SliderCaptcha` 和 `createClient`。在本仓库的 `web/` 目录执行 `npm ci` 和 `npm pack`，然后在业务项目中用 `npm install <生成的 .tgz 文件路径>` 安装。组件的 `onSuccess` 和 `onReset` 分别用于保存和清空凭证。[React 表单示例](web/react-demo.tsx)

**提交表单**时，将当前凭证保存到局部变量 `loginToken`，然后清空表单中的凭证状态并禁用提交按钮。用同一个客户端生成 `X-Sieve-Token` 请求头，用户名、密码等字段照常放在请求体里。

```js
const headers = await client.tokenHeaders(loginToken);
const response = await fetch("/login", {
  method: "POST", headers, body: new FormData(form), redirect: "error"
});
```

请求结束后，在 `finally` 中调用 `widget.reset()`（React 使用 `ref.current?.reset()`），让用户可以再次验证。

## 有效期与部署

| 配置 | 默认值 | 调整方式 |
| --- | --- | --- |
| 拼图有效期 | 2 分钟 | `sieve.WithChallengeTTL(d)`，最短 121 毫秒 |
| 业务凭证有效期 | 1 分钟 | `sieve.WithTokenTTL(d)`，最短 1 毫秒 |
| 存储 | 进程内存 | `sieve.WithRedis(client, "my-app:captcha")` |

将选项传给 `sieve.New(...)`。多实例部署时，各副本使用同一 Redis 实例和命名空间，以便在不同副本上签发和消费凭证。需要 Redis 6.2 或更高版本，客户端由业务方创建和关闭。运行示例时可用 `SIEVE_REDIS_ADDR` 指定 Redis 地址。

<details>
<summary>HTTP 接口速查</summary>

以下路径均相对于挂载前缀。取题和作答使用 `application/json`。

| 接口 | 用途 |
| --- | --- |
| `GET /widget.js` | 加载浏览器挂件 |
| `POST /challenge` | 提交 `{action}`，获取题目 ID、拼图图片和尺寸 |
| `POST /key` | 领取加密作答或业务凭证所需的一次性公钥 |
| `POST /verify` | 提交 `{id, proof}`，验证成功后在 `token` 字段返回加密凭证 |

取题和作答成功时，`X-Sieve-Expires-In-Ms` 给出本次签发的拼图或凭证的有效期，单位为毫秒。作答返回 `422` 时重新取题。受保护的业务接口收到缺失、过期、已使用或用途不符的凭证时返回 `403`。

</details>

## 开发与测试

- **Go**　在仓库根目录执行 `go test ./...` 和 `go vet ./...`。设置 `SIEVE_TEST_REDIS_ADDR` 可运行 Redis 集成测试。
- **前端**　修改 `web/` 源码后，在该目录执行 `npm ci` 和 `npm run build`，重新生成组件包、内嵌挂件和示例脚本。
- **浏览器测试**　前端构建后，在 `web/` 执行 `npx playwright install chromium`。设置 `SIEVE_TEST_BROWSER=1`，在仓库根目录运行 `go test -count=1 -run TestBrowserExamples .`。
