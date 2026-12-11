const form = document.querySelector("form");
const submit = form.querySelector(".submit");
const result = form.querySelector("output");
let token = "";
const client = Sieve.createClient("/api/sieve", "login");
const widget = Sieve.mount(document.getElementById("example"), {
  ...client,
  onSuccess(value) { token = value; submit.disabled = false; },
  onReset() { token = ""; submit.disabled = true; }
});
form.addEventListener("submit", async event => {
  event.preventDefault();
  if (!token) return;
  const loginToken = token;
  token = ""; submit.disabled = true;
  result.textContent = "正在模拟登录…";
  try {
    const response = await fetch("/login", { method: "POST", credentials: "same-origin", redirect: "error",
      headers: { ...await client.tokenHeaders(loginToken), "Content-Type": "application/json" },
      body: JSON.stringify({ rememberMe: false }),
    });
    result.textContent = response.ok ? "模拟登录成功" : "模拟登录未完成，请重新验证后再试";
  } catch { result.textContent = "模拟登录未完成，请重新验证后再试"; }
  widget.reset();
});
