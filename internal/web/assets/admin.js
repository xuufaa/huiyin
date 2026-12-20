"use strict";

const statusNames = {
  pending: "待处理",
  in_progress: "处理中",
  completed: "已完结",
  archived: "已归档"
};
const pageError = document.getElementById("page-error");
const list = document.getElementById("conversation-list");
const searchForm = document.getElementById("search-form");
const detail = document.getElementById("conversation-detail");
const emptyDetail = document.getElementById("empty-detail");
const replyForm = document.getElementById("reply-form");
const replyButton = document.getElementById("reply-button");
let currentPage = 1;
let total = 0;
let selectedID = "";
let loading = false;

async function request(path, options = {}) {
  const response = await fetch(path, {
    ...options,
    credentials: "same-origin",
    cache: "no-store",
    headers: {
      ...(options.body ? { "Content-Type": "application/json" } : {}),
      ...options.headers
    }
  });
  if (response.status === 401) {
    window.location.assign("/admin/login");
    throw new Error("登录状态已过期，请重新登录。");
  }
  if (!response.ok) {
    const result = await response.json().catch(() => ({}));
    throw new Error(result.message || "请求失败，请稍后重试。");
  }
  return response.status === 204 ? null : response.json();
}

function showPageError(message) {
  pageError.textContent = message;
  pageError.hidden = !message;
}

function formatTime(value) {
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? "" : date.toLocaleString("zh-CN");
}

function makeElement(tag, className, text) {
  const element = document.createElement(tag);
  if (className) element.className = className;
  if (text !== undefined) element.textContent = text;
  return element;
}

async function loadConversations() {
  if (loading) return;
  loading = true;
  showPageError("");
  const params = new URLSearchParams({
    page: String(currentPage),
    q: document.getElementById("search-query").value.trim(),
    status: document.getElementById("status-filter").value
  });
  try {
    const result = await request(`/admin/api/conversations?${params}`);
    total = result.total;
    document.getElementById("result-count").textContent = `共 ${total} 条`;
    document.getElementById("page-number").textContent =
      `第 ${currentPage} / ${Math.max(1, Math.ceil(total / result.pageSize))} 页`;
    document.getElementById("previous-page").disabled = currentPage <= 1;
    document.getElementById("next-page").disabled = currentPage * result.pageSize >= total;
    list.replaceChildren();
    for (const item of result.items) {
      const button = makeElement("button", "conversation-item");
      button.type = "button";
      button.dataset.id = item.id;
      if (item.id === selectedID) button.classList.add("selected");
      const heading = makeElement("span", "item-heading");
      heading.append(
        makeElement("strong", "", item.title),
        makeElement("span", "status-pill", statusNames[item.status] || item.status)
      );
      button.append(
        heading,
        makeElement("span", "item-meta", `${item.nickname} · ${item.id}`),
        makeElement("time", "item-time", formatTime(item.updatedAt))
      );
      list.append(button);
    }
    if (result.items.length === 0) {
      list.append(makeElement("p", "muted empty-list", "没有符合条件的留言。"));
    } else if (!selectedID || !result.items.some((item) => item.id === selectedID)) {
      await selectConversation(result.items[0].id);
    }
  } catch (error) {
    showPageError(error instanceof Error ? error.message : "读取留言列表失败。");
  } finally {
    loading = false;
  }
}

async function selectConversation(id) {
  selectedID = id;
  showPageError("");
  try {
    const conversation = await request(`/admin/api/conversations/${encodeURIComponent(id)}`);
    renderConversation(conversation);
    list.querySelectorAll(".conversation-item").forEach((item) => {
      item.classList.toggle("selected", item.dataset.id === id);
    });
  } catch (error) {
    showPageError(error instanceof Error ? error.message : "读取留言详情失败。");
  }
}

function renderConversation(conversation) {
  emptyDetail.hidden = true;
  detail.hidden = false;
  document.getElementById("detail-id").textContent = conversation.id;
  document.getElementById("detail-title").textContent = conversation.title;
  const email = conversation.email ? ` · 邮箱：${conversation.email}` : "";
  const reply = conversation.replyRequested ? " · 访客希望收到回复" : "";
  document.getElementById("detail-meta").textContent =
    `${conversation.nickname} · 频道：${conversation.channel}${email}${reply} · 创建于 ${formatTime(conversation.createdAt)}`;
  document.getElementById("detail-status").value = conversation.status;

  const messageList = document.getElementById("message-list");
  messageList.replaceChildren();
  for (const message of conversation.messages || []) {
    const item = makeElement("article", `message ${message.sender === "admin" ? "from-admin" : ""}`);
    const heading = makeElement("header", "message-heading");
    heading.append(
      makeElement("strong", "", message.sender === "admin" ? "管理员" : "访客"),
      makeElement("time", "", formatTime(message.createdAt))
    );
    item.append(heading, makeElement("p", "message-body", message.body));
    messageList.append(item);
  }
  const archived = conversation.status === "archived";
  document.getElementById("reply-body").disabled = archived;
  replyButton.disabled = archived;
  replyButton.textContent = archived ? "已归档，无法回复" : "发送回复";
}

searchForm.addEventListener("submit", (event) => {
  event.preventDefault();
  currentPage = 1;
  selectedID = "";
  loadConversations();
});

document.getElementById("status-filter").addEventListener("change", () => {
  currentPage = 1;
  selectedID = "";
  loadConversations();
});

list.addEventListener("click", (event) => {
  const button = event.target.closest(".conversation-item");
  if (button) selectConversation(button.dataset.id);
});

document.getElementById("previous-page").addEventListener("click", () => {
  if (currentPage > 1) {
    currentPage--;
    selectedID = "";
    loadConversations();
  }
});

document.getElementById("next-page").addEventListener("click", () => {
  if (currentPage * 30 < total) {
    currentPage++;
    selectedID = "";
    loadConversations();
  }
});

document.getElementById("detail-status").addEventListener("change", async (event) => {
  if (!selectedID) return;
  try {
    const conversation = await request(`/admin/api/conversations/${encodeURIComponent(selectedID)}/status`, {
      method: "POST",
      body: JSON.stringify({ status: event.target.value })
    });
    renderConversation(conversation);
    await loadConversations();
  } catch (error) {
    showPageError(error instanceof Error ? error.message : "更新状态失败。");
  }
});

replyForm.addEventListener("submit", async (event) => {
  event.preventDefault();
  const error = document.getElementById("reply-error");
  error.hidden = true;
  replyButton.disabled = true;
  replyButton.textContent = "正在发送…";
  try {
    const conversation = await request(`/admin/api/conversations/${encodeURIComponent(selectedID)}/messages`, {
      method: "POST",
      body: JSON.stringify({ body: document.getElementById("reply-body").value })
    });
    document.getElementById("reply-body").value = "";
    renderConversation(conversation);
    await loadConversations();
  } catch (reason) {
    error.textContent = reason instanceof Error ? reason.message : "回复失败。";
    error.hidden = false;
  } finally {
    replyButton.disabled = document.getElementById("detail-status").value === "archived";
    replyButton.textContent = "发送回复";
  }
});

document.getElementById("logout-button").addEventListener("click", async () => {
  try {
    await request("/admin/logout", { method: "POST" });
  } finally {
    window.location.assign("/admin/login");
  }
});

loadConversations();
