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

内嵌挂件和两个示例都使用 ES5 语法，可用普通 `<script>` 加载。运行时需要 Promise、Map、Symbol 等基础 API，以及 Fetch、TextEncoder、TextDecoder 和 Web Crypto（P-256 ECDH、SHA-256、AES-GCM）。缺少 Pointer Events 的浏览器可使用鼠标、触摸或键盘完成拼图。React 包保留 ES 模块入口，宿主项目需按自己的目标浏览器打包 React 和业务代码。

HTML 和 React 示例均已在 Chromium 49.0.2623.75（Electron 0.37.8）和 Chromium 64.0.3240.0 上实测通过，覆盖取题、验证和携带凭证提交登录。

**普通网页**从挂载路径加载带内容哈希的脚本。使用 Go 的 `html/template` 时，将 `path.Join("/api/sieve", sieve.WidgetFilename())` 作为 `WidgetURL` 传给模板。验证通过时保存凭证，换题时清空凭证。[HTML 表单示例](web/html-demo.js)

```html
<div id="captcha">正在加载拼图… 若长时间未显示，请升级浏览器后重试。</div>
<script src="{{.WidgetURL}}"></script>
<script>
  var client = Sieve.createClient("/api/sieve", "login");
  var token = "";
  var widget = Sieve.mount(document.getElementById("captcha"), {
    endpoint: client.endpoint,
    action: client.action,
    onSuccess: function (value) { token = value; },
    onReset: function () { token = ""; }
  });
</script>
```

**静态 HTML** 在生成页面时把文件名写入 `<script src>`。在业务项目中运行 `go list -f '{{range .EmbedFiles}}{{println .}}{{end}}' github.com/go-wheels/sieve` 可以列出内嵌文件，其中也包含拼图底图。选择匹配 `assets/widget.<hash>.js` 的那一行，取文件名并拼到挂载路径后即可。本仓库的前端构建会自动生成带完整地址的[静态 HTML 示例](examples/demo/public/index.html)。

**React 项目**使用 `sieve-react` 导出的 `SliderCaptcha` 和 `createClient`。在本仓库的 `web/` 目录执行 `npm ci` 和 `npm pack`，然后在业务项目中用 `npm install <生成的 .tgz 文件路径>` 安装。组件的 `onSuccess` 和 `onReset` 分别用于保存和清空凭证。[React 表单示例](web/react-demo.tsx)

**提交表单**时，将当前凭证保存到局部变量 `loginToken`，然后清空表单中的凭证状态并禁用提交按钮。用同一个客户端生成 `X-Sieve-Token` 请求头，用户名、密码等字段照常放在请求体里。

```js
client.tokenHeaders(loginToken).then(function (headers) {
  return fetch("/login", {
    method: "POST", headers: headers, body: new FormData(form),
    credentials: "same-origin", redirect: "error"
  });
});
```

无论请求成功还是失败，都要调用 `widget.reset()`（React 使用 `ref.current?.reset()`），让用户可以再次验证。

## 有效期与部署

| 配置 | 默认值 | 调整方式 |
| --- | --- | --- |
| 拼图有效期 | 2 分钟 | `sieve.WithChallengeTTL(d)`，最短 121 毫秒 |
| 业务凭证有效期 | 1 分钟 | `sieve.WithTokenTTL(d)`，最短 1 毫秒 |
| 存储 | 进程内存 | `sieve.WithRedis(client, "my-app:captcha")` |

将选项传给 `sieve.New(...)`。多实例部署时，各副本使用同一 Redis 实例和命名空间，以便在不同副本上签发和消费凭证。需要 Redis 6.2 或更高版本，客户端由业务方创建和关闭。运行示例时可用 `SIEVE_REDIS_ADDR` 指定 Redis 地址。

**Nginx 和 CDN** 可以将成功返回的 `widget.<hash>.js` 缓存一年。Go 路由会发送 `Cache-Control: public, max-age=31536000, immutable`。对引用脚本的入口 HTML 设置 `Cache-Control: no-cache`，让浏览器和 CDN 每次复用页面前校验版本。验证码 API 继续使用 `no-store`。

滚动发布时，先把新版本的 `assets/widget.<hash>.js` 发布到所有回源节点可访问的静态目录或对象存储，并确认通过公开脚本地址可以取到文件，再切换 HTML。共享静态源应对成功的脚本响应设置相同的长期缓存头，并在旧页面和回滚仍可能引用时保留旧文件。每个 Go 二进制只提供它内嵌的那个版本。

<details>
<summary>HTTP 接口速查</summary>

以下路径均相对于挂载前缀。取题和作答使用 `application/json`。

| 接口 | 用途 |
| --- | --- |
| `GET /widget.<hash>.js` | 加载浏览器挂件，文件名由 `sieve.WidgetFilename()` 提供 |
| `POST /challenge` | 提交 `{action}`，获取题目 ID、拼图图片和尺寸 |
| `POST /key` | 领取加密作答或业务凭证所需的一次性公钥 |
| `POST /verify` | 提交 `{id, proof}`，验证成功后在 `token` 字段返回加密凭证 |

取题和作答成功时，`X-Sieve-Expires-In-Ms` 给出本次签发的拼图或凭证的有效期，单位为毫秒。作答返回 `422` 时重新取题。受保护的业务接口收到缺失、过期、已使用或用途不符的凭证时返回 `403`。

</details>

## 开发与测试

- **Go**　在仓库根目录执行 `go test ./...` 和 `go vet ./...`。设置 `SIEVE_TEST_REDIS_ADDR` 可运行 Redis 集成测试。
- **前端**　修改 `web/` 源码后，在该目录执行 `npm ci` 和 `npm run build`，重新生成组件包、内嵌挂件和示例脚本。
- **浏览器测试**　前端构建后，在 `web/` 执行 `npx playwright install chromium`。设置 `SIEVE_TEST_BROWSER=1`，在仓库根目录运行 `go test -count=1 -run TestBrowserExamples .`。
