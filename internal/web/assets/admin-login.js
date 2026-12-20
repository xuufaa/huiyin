"use strict";

const form = document.getElementById("login-form");
const button = document.getElementById("login-button");
const error = document.getElementById("login-error");

form.addEventListener("submit", async (event) => {
  event.preventDefault();
  error.hidden = true;
  button.disabled = true;
  button.textContent = "正在验证…";

  try {
    const response = await fetch("/admin/login", {
      method: "POST",
      headers: { "Content-Type": "application/x-www-form-urlencoded" },
      credentials: "same-origin",
      cache: "no-store",
      body: new URLSearchParams(new FormData(form))
    });
    const result = await response.json();
    if (!response.ok) {
      throw new Error(result.message || "登录失败，请稍后重试。");
    }
    window.location.assign(result.redirect);
  } catch (reason) {
    error.textContent = reason instanceof Error ? reason.message : "登录失败，请稍后重试。";
    error.hidden = false;
  } finally {
    button.disabled = false;
    button.textContent = "安全登录";
  }
});
