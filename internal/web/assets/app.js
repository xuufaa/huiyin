"use strict";

const form = document.getElementById("message-form");
const submitButton = document.getElementById("submit-button");
const formError = document.getElementById("form-error");
const credentialCard = document.getElementById("credential-card");
const copyStatus = document.getElementById("copy-status");
const printCredentialsButton = document.getElementById("print-credentials");
const lookupForm = document.getElementById("lookup-form");
const lookupButton = document.getElementById("lookup-button");
const lookupError = document.getElementById("lookup-error");
const conversationCard = document.getElementById("conversation-card");
const replyForm = document.getElementById("reply-form");
const replyButton = document.getElementById("reply-button");
const replyError = document.getElementById("reply-error");
const activeCredentials = { id: "", credential: "" };

async function postJSON(path, payload) {
  const response = await fetch(path, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    cache: "no-store",
    credentials: "same-origin",
    body: JSON.stringify(payload)
  });
  const result = await response.json();
  if (!response.ok) {
    throw new Error(result.message || "请求失败，请稍后重试。");
  }
  return result;
}

function showError(element, error, fallback) {
  element.textContent = error instanceof Error ? error.message : fallback;
  element.hidden = false;
}

function renderConversation(conversation) {
  const statuses = {
    pending: "待处理",
    in_progress: "处理中",
    completed: "已完结",
    archived: "已归档"
  };
  document.getElementById("conversation-title").textContent = conversation.title;
  document.getElementById("conversation-channel").textContent = `频道：${conversation.channel}`;
  const status = document.getElementById("conversation-status");
  status.textContent = statuses[conversation.status] || "未知状态";
  status.dataset.status = conversation.status;

  const messages = document.getElementById("conversation-messages");
  messages.replaceChildren();
  for (const message of conversation.messages || []) {
    const item = document.createElement("article");
    item.className = `conversation-message ${message.sender === "admin" ? "from-admin" : "from-visitor"}`;

    const heading = document.createElement("div");
    heading.className = "message-heading";
    const sender = document.createElement("strong");
    sender.textContent = message.sender === "admin" ? "管理员" : "我";
    const time = document.createElement("time");
    time.dateTime = message.createdAt;
    const parsedTime = new Date(message.createdAt);
    time.textContent = Number.isNaN(parsedTime.getTime()) ? "" : parsedTime.toLocaleString("zh-CN");
    heading.append(sender, time);

    const body = document.createElement("p");
    body.textContent = message.body;
    item.append(heading, body);
    messages.append(item);
  }

  const archived = conversation.status === "archived";
  document.getElementById("reply-body").disabled = archived;
  replyButton.disabled = archived;
  replyError.hidden = !archived;
  replyError.textContent = archived ? "该留言已归档，无法继续发送消息。" : "";
  conversationCard.hidden = false;
}

form.addEventListener("submit", async (event) => {
  event.preventDefault();
  formError.hidden = true;
  formError.textContent = "";

  if (!window.turnstile) {
    formError.textContent = "人机验证组件暂时不可用，请刷新页面后重试。";
    formError.hidden = false;
    return;
  }
  const token = window.turnstile.getResponse();
  if (!token) {
    formError.textContent = "请先完成人机验证。";
    formError.hidden = false;
    return;
  }

  const data = new FormData(form);
  const payload = {
    nickname: data.get("nickname"),
    title: data.get("title"),
    body: data.get("body"),
    email: data.get("email"),
    replyRequested: data.get("replyRequested") === "on",
    channel: data.get("channel"),
    turnstileToken: token
  };

  submitButton.disabled = true;
  submitButton.textContent = "正在安全提交…";
  try {
    const response = await fetch("/api/v1/conversations", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      cache: "no-store",
      credentials: "same-origin",
      body: JSON.stringify(payload)
    });
    const result = await response.json();
    if (!response.ok) {
      throw new Error(result.message || "提交失败，请稍后重试。");
    }

    document.getElementById("result-id").textContent = result.id;
    document.getElementById("result-credential").textContent = result.credential;
    credentialCard.hidden = false;
    form.hidden = true;
    window.scrollTo({ top: credentialCard.offsetTop, behavior: "smooth" });
  } catch (error) {
    formError.textContent = error instanceof Error ? error.message : "提交失败，请稍后重试。";
    formError.hidden = false;
    if (window.turnstile) {
      window.turnstile.reset();
    }
  } finally {
    submitButton.disabled = false;
    submitButton.textContent = "安全提交";
  }
});

lookupForm.addEventListener("submit", async (event) => {
  event.preventDefault();
  lookupError.hidden = true;
  conversationCard.hidden = true;
  document.getElementById("conversation-messages").replaceChildren();
  activeCredentials.id = "";
  activeCredentials.credential = "";
  const formData = new FormData(lookupForm);
  const credentials = {
    id: String(formData.get("id") || "").trim(),
    credential: String(formData.get("credential") || "").trim()
  };

  lookupButton.disabled = true;
  lookupButton.textContent = "正在安全查询…";
  try {
    const conversation = await postJSON("/api/v1/conversations/lookup", credentials);
    activeCredentials.id = credentials.id;
    activeCredentials.credential = credentials.credential;
    document.getElementById("lookup-credential").value = "";
    renderConversation(conversation);
    conversationCard.scrollIntoView({ behavior: "smooth", block: "start" });
  } catch (error) {
    showError(lookupError, error, "查询失败，请稍后重试。");
  } finally {
    lookupButton.disabled = false;
    lookupButton.textContent = "安全查询";
  }
});

replyForm.addEventListener("submit", async (event) => {
  event.preventDefault();
  replyError.hidden = true;
  const body = document.getElementById("reply-body").value.trim();
  replyButton.disabled = true;
  replyButton.textContent = "正在发送…";
  try {
    const conversation = await postJSON("/api/v1/conversations/messages", {
      ...activeCredentials,
      body
    });
    document.getElementById("reply-body").value = "";
    renderConversation(conversation);
  } catch (error) {
    showError(replyError, error, "发送失败，请稍后重试。");
  } finally {
    replyButton.disabled = document.getElementById("conversation-status").dataset.status === "archived";
    replyButton.textContent = "发送留言";
  }
});

document.querySelectorAll("[data-copy]").forEach((button) => {
  button.addEventListener("click", async () => {
    const target = document.getElementById(button.dataset.copy);
    try {
      await navigator.clipboard.writeText(target.textContent);
      copyStatus.textContent = "已复制。请妥善保存，不要分享查询凭证。";
    } catch {
      copyStatus.textContent = "无法自动复制，请长按并手动复制。";
    }
  });
});

printCredentialsButton.addEventListener("click", () => {
  if (typeof window.print !== "function") {
    copyStatus.textContent = "当前浏览器不支持打印，请使用复制按钮保存留言编号和查询凭证。";
    return;
  }
  window.print();
});
