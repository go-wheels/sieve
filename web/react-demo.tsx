import { useRef, useState } from "react";
import { createRoot } from "react-dom/client";
import { createClient, SliderCaptcha, type SliderCaptchaHandle } from "sieve-react";

const client = createClient("/api/sieve", "login");

function LoginForm() {
  const [token, setToken] = useState("");
  const [result, setResult] = useState("");
  const captcha = useRef<SliderCaptchaHandle>(null);
  return <form onSubmit={async event => {
    event.preventDefault();
    if (!token) return;
    setToken("");
    setResult("正在模拟登录…");
    try {
      const response = await fetch("/login", { method: "POST", credentials: "same-origin", redirect: "error",
        headers: { ...await client.tokenHeaders(token), "Content-Type": "application/json" },
        body: JSON.stringify({ rememberMe: false }),
      });
      setResult(response.ok ? "模拟登录成功" : "模拟登录未完成，请重新验证后再试");
    } catch { setResult("模拟登录未完成，请重新验证后再试"); }
    captcha.current?.reset();
  }}>
    <SliderCaptcha ref={captcha} {...client}
      onReset={() => setToken("")} onSuccess={setToken} />
    <button className="submit" disabled={!token}>模拟登录</button>
    <output>{result}</output>
  </form>;
}
createRoot(document.getElementById("example")!).render(<LoginForm />);

