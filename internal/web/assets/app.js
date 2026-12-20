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
let currentConversation = null;
const i18n = window.huiyinI18n;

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
    throw new Error(i18n.apiErrorMessage(result));
  }
  return result;
}

function showError(element, error, fallback) {
  element.textContent = error instanceof Error ? error.message : i18n.t(fallback);
  element.hidden = false;
}

function renderConversation(conversation) {
  currentConversation = conversation;
  const statuses = {
    pending: "statusPending",
    in_progress: "statusInProgress",
    completed: "statusCompleted",
    archived: "statusArchived"
  };
  document.getElementById("conversation-title").textContent = conversation.title;
  const channelLabel = conversation.channel === "default"
    ? i18n.t("defaultChannel")
    : conversation.channel;
  document.getElementById("conversation-channel").textContent = `${i18n.t("channelPrefix")}${channelLabel}`;
  const status = document.getElementById("conversation-status");
  status.textContent = i18n.t(statuses[conversation.status] || "statusUnknown");
  status.dataset.status = conversation.status;

  const messages = document.getElementById("conversation-messages");
  messages.replaceChildren();
  for (const message of conversation.messages || []) {
    const item = document.createElement("article");
    item.className = `conversation-message ${message.sender === "admin" ? "from-admin" : "from-visitor"}`;

    const heading = document.createElement("div");
    heading.className = "message-heading";
    const sender = document.createElement("strong");
    sender.textContent = message.sender === "admin" ? i18n.t("adminSender") : i18n.t("visitorSender");
    const time = document.createElement("time");
    time.dateTime = message.createdAt;
    time.textContent = i18n.formatDate(message.createdAt);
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
  replyError.textContent = archived ? i18n.t("archivedReply") : "";
  conversationCard.hidden = false;
}

document.addEventListener("huiyin-language-change", () => {
  if (currentConversation) renderConversation(currentConversation);
});

form.addEventListener("submit", async (event) => {
  event.preventDefault();
  formError.hidden = true;
  formError.textContent = "";

  if (!window.turnstile) {
    formError.textContent = i18n.t("turnstileUnavailable");
    formError.hidden = false;
    return;
  }
  const token = window.turnstile.getResponse();
  if (!token) {
    formError.textContent = i18n.t("completeTurnstile");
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
  submitButton.textContent = i18n.t("submitInProgress");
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
      throw new Error(i18n.apiErrorMessage(result, "submitFailed"));
    }

    document.getElementById("result-id").textContent = result.id;
    document.getElementById("result-credential").textContent = result.credential;
    credentialCard.hidden = false;
    form.hidden = true;
    window.scrollTo({ top: credentialCard.offsetTop, behavior: "smooth" });
  } catch (error) {
    formError.textContent = error instanceof Error ? error.message : i18n.t("submitFailed");
    formError.hidden = false;
    if (window.turnstile) {
      window.turnstile.reset();
    }
  } finally {
    submitButton.disabled = false;
    submitButton.textContent = i18n.t("submitButton");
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
  lookupButton.textContent = i18n.t("lookupInProgress");
  try {
    const conversation = await postJSON("/api/v1/conversations/lookup", credentials);
    activeCredentials.id = credentials.id;
    activeCredentials.credential = credentials.credential;
    document.getElementById("lookup-credential").value = "";
    renderConversation(conversation);
    conversationCard.scrollIntoView({ behavior: "smooth", block: "start" });
  } catch (error) {
    showError(lookupError, error, "lookupFailed");
  } finally {
    lookupButton.disabled = false;
    lookupButton.textContent = i18n.t("lookupButton");
  }
});

replyForm.addEventListener("submit", async (event) => {
  event.preventDefault();
  replyError.hidden = true;
  const body = document.getElementById("reply-body").value.trim();
  replyButton.disabled = true;
  replyButton.textContent = i18n.t("replyInProgress");
  try {
    const conversation = await postJSON("/api/v1/conversations/messages", {
      ...activeCredentials,
      body
    });
    document.getElementById("reply-body").value = "";
    renderConversation(conversation);
  } catch (error) {
    showError(replyError, error, "replyFailed");
  } finally {
    replyButton.disabled = document.getElementById("conversation-status").dataset.status === "archived";
    replyButton.textContent = i18n.t("sendMessageButton");
  }
});

document.querySelectorAll("[data-copy]").forEach((button) => {
  button.addEventListener("click", async () => {
    const target = document.getElementById(button.dataset.copy);
    try {
      await navigator.clipboard.writeText(target.textContent);
      copyStatus.textContent = i18n.t("copied");
    } catch {
      copyStatus.textContent = i18n.t("copyFailed");
    }
  });
});

printCredentialsButton.addEventListener("click", () => {
  if (typeof window.print !== "function") {
    copyStatus.textContent = i18n.t("printUnsupported");
    return;
  }
  window.print();
});
