"use strict";

(() => {
  const messages = {
    "zh-CN": {
      brandName: "惠音",
      languageLabel: "语言",
      pageTitle: "私密留言",
      introTitle: "给我们留一封私密留言",
      introDescription: "提交后请保存留言编号和查询凭证。凭证只展示一次，遗失后无法通过编号找回。",
      nicknameLabel: "昵称",
      titleLabel: "标题",
      messageLabel: "留言内容",
      channelLabel: "频道",
      defaultChannel: "默认",
      replyRequestedLabel: "我希望收到回复",
      emailLabel: "联系邮箱（选填）",
      submitButton: "安全提交",
      privacyNote: "请勿在留言中填写银行卡、密码等高度敏感信息。留言不会公开展示，站点管理员可查看和处理。",
      savedTitle: "留言已安全保存",
      savedDescription: "请立即保存以下信息。查询时需要同时输入留言编号和查询凭证。",
      idLabel: "留言编号",
      copyIDButton: "复制编号",
      credentialLabel: "查询凭证",
      copyCredentialButton: "复制凭证",
      credentialWarning: "查询凭证只显示这一次。遗失后无法通过留言编号找回，系统也不会通过 Telegram 发送凭证。",
      printNote: "需要纸质或 PDF 副本时，可使用下方按钮，并在系统打印预览中选择“保存为 PDF”。凭证仅由当前浏览器打印，不会上传生成 PDF。",
      printButton: "打印 / 保存为 PDF",
      lookupTitle: "查询或继续留言",
      lookupDescription: "输入提交后保存的留言编号和查询凭证。凭证不会保存在浏览器中。",
      lookupButton: "安全查询",
      conversationLabel: "私密会话",
      followupLabel: "继续留言",
      sendMessageButton: "发送留言",
      footerNote: "本服务使用 Cloudflare Turnstile 防止滥用。访问本网站即表示留言内容将由本站保存并由管理员处理。",
      hostedBy: "托管于惠音",
      statusPending: "待处理",
      statusInProgress: "处理中",
      statusCompleted: "已完结",
      statusArchived: "已归档",
      statusUnknown: "未知状态",
      adminSender: "管理员",
      visitorSender: "我",
      channelPrefix: "频道：",
      requestedReplyMeta: "访客希望收到回复",
      createdAtMeta: "创建于",
      submitInProgress: "正在安全提交…",
      lookupInProgress: "正在安全查询…",
      replyInProgress: "正在发送…",
      turnstileUnavailable: "人机验证组件暂时不可用，请刷新页面后重试。",
      completeTurnstile: "请先完成人机验证。",
      submitFailed: "提交失败，请稍后重试。",
      lookupFailed: "查询失败，请稍后重试。",
      replyFailed: "发送失败，请稍后重试。",
      requestFailed: "请求失败，请稍后重试。",
      invalidSubmission: "提交内容不正确，请检查后重试。",
      captchaRejected: "人机验证未通过，请重新验证。",
      captchaUnavailable: "人机验证暂时不可用，请稍后重试。",
      rateLimited: "操作次数过多，请稍后再试。",
      invalidCredentials: "留言编号或查询凭证不正确。",
      conversationArchived: "该留言已归档，无法继续发送消息。",
      invalidRequest: "请求格式不正确，请检查后重试。",
      invalidMessage: "留言不能为空，且不能超过 10000 个字符。",
      requestCancelled: "请求已取消，请重试。",
      archivedReply: "该留言已归档，无法继续发送消息。",
      copied: "已复制。请妥善保存，不要分享查询凭证。",
      copyFailed: "无法自动复制，请长按并手动复制。",
      printUnsupported: "当前浏览器不支持打印，请使用复制按钮保存留言编号和查询凭证。"
    },
    "zh-TW": {
      brandName: "惠音",
      languageLabel: "語言",
      pageTitle: "私密留言",
      introTitle: "給我們留一封私密留言",
      introDescription: "提交後請保存留言編號和查詢憑證。憑證只顯示一次，遺失後無法透過編號找回。",
      nicknameLabel: "暱稱",
      titleLabel: "標題",
      messageLabel: "留言內容",
      channelLabel: "頻道",
      defaultChannel: "預設",
      replyRequestedLabel: "我希望收到回覆",
      emailLabel: "聯絡電子郵件（選填）",
      submitButton: "安全提交",
      privacyNote: "請勿在留言中填寫銀行卡、密碼等高度敏感資訊。留言不會公開顯示，網站管理員可查看和處理。",
      savedTitle: "留言已安全保存",
      savedDescription: "請立即保存以下資訊。查詢時需要同時輸入留言編號和查詢憑證。",
      idLabel: "留言編號",
      copyIDButton: "複製編號",
      credentialLabel: "查詢憑證",
      copyCredentialButton: "複製憑證",
      credentialWarning: "查詢憑證只顯示這一次。遺失後無法透過留言編號找回，系統也不會透過 Telegram 傳送憑證。",
      printNote: "需要紙本或 PDF 副本時，可使用下方按鈕，並在系統列印預覽中選擇「儲存為 PDF」。憑證僅由目前瀏覽器列印，不會上傳生成 PDF。",
      printButton: "列印 / 儲存為 PDF",
      lookupTitle: "查詢或繼續留言",
      lookupDescription: "輸入提交後保存的留言編號和查詢憑證。憑證不會保存在瀏覽器中。",
      lookupButton: "安全查詢",
      conversationLabel: "私密對話",
      followupLabel: "繼續留言",
      sendMessageButton: "傳送留言",
      footerNote: "本服務使用 Cloudflare Turnstile 防止濫用。造訪本網站即表示留言內容將由本站保存並由管理員處理。",
      hostedBy: "託管於惠音",
      statusPending: "待處理",
      statusInProgress: "處理中",
      statusCompleted: "已完成",
      statusArchived: "已封存",
      statusUnknown: "未知狀態",
      adminSender: "管理員",
      visitorSender: "我",
      channelPrefix: "頻道：",
      requestedReplyMeta: "訪客希望收到回覆",
      createdAtMeta: "建立於",
      submitInProgress: "正在安全提交…",
      lookupInProgress: "正在安全查詢…",
      replyInProgress: "正在傳送…",
      turnstileUnavailable: "人機驗證元件暫時無法使用，請重新整理頁面後再試。",
      completeTurnstile: "請先完成人機驗證。",
      submitFailed: "提交失敗，請稍後再試。",
      lookupFailed: "查詢失敗，請稍後再試。",
      replyFailed: "傳送失敗，請稍後再試。",
      requestFailed: "請求失敗，請稍後再試。",
      invalidSubmission: "提交內容不正確，請檢查後再試。",
      captchaRejected: "人機驗證未通過，請重新驗證。",
      captchaUnavailable: "人機驗證暫時無法使用，請稍後再試。",
      rateLimited: "操作次數過多，請稍後再試。",
      invalidCredentials: "留言編號或查詢憑證不正確。",
      conversationArchived: "此留言已封存，無法繼續傳送訊息。",
      invalidRequest: "請求格式不正確，請檢查後再試。",
      invalidMessage: "留言不可為空，且不能超過 10000 個字元。",
      requestCancelled: "請求已取消，請重試。",
      archivedReply: "此留言已封存，無法繼續傳送訊息。",
      copied: "已複製。請妥善保存，勿分享查詢憑證。",
      copyFailed: "無法自動複製，請長按並手動複製。",
      printUnsupported: "目前瀏覽器不支援列印，請使用複製按鈕保存留言編號和查詢憑證。"
    },
    en: {
      brandName: "Huiyin",
      languageLabel: "Language",
      pageTitle: "Private message",
      introTitle: "Send us a private message",
      introDescription: "Save your message ID and lookup credential after submitting. The credential is shown only once and cannot be recovered using the ID.",
      nicknameLabel: "Name",
      titleLabel: "Subject",
      messageLabel: "Message",
      channelLabel: "Category",
      defaultChannel: "Default",
      replyRequestedLabel: "I would like a reply",
      emailLabel: "Contact email (optional)",
      submitButton: "Submit securely",
      privacyNote: "Do not include highly sensitive information such as bank card details or passwords. Messages are private; the site administrator can view and handle them.",
      savedTitle: "Message saved securely",
      savedDescription: "Save these details now. You will need both the message ID and lookup credential to check for replies.",
      idLabel: "Message ID",
      copyIDButton: "Copy ID",
      credentialLabel: "Lookup credential",
      copyCredentialButton: "Copy credential",
      credentialWarning: "Your lookup credential is shown only once. It cannot be recovered using the message ID, and it will never be sent through Telegram.",
      printNote: "To keep a paper or PDF copy, use the button below and choose “Save as PDF” in the print dialog. Printing happens in your browser; no PDF is uploaded.",
      printButton: "Print / Save as PDF",
      lookupTitle: "Check or continue a conversation",
      lookupDescription: "Enter the message ID and lookup credential you saved after submitting. The credential is not stored in your browser.",
      lookupButton: "Look up securely",
      conversationLabel: "Private conversation",
      followupLabel: "Your message",
      sendMessageButton: "Send message",
      footerNote: "This service uses Cloudflare Turnstile to prevent abuse. By using this site, you agree that your message will be stored here and handled by the site administrator.",
      hostedBy: "Hosted by Huiyin",
      statusPending: "Pending",
      statusInProgress: "In progress",
      statusCompleted: "Completed",
      statusArchived: "Archived",
      statusUnknown: "Unknown status",
      adminSender: "Administrator",
      visitorSender: "You",
      channelPrefix: "Category: ",
      requestedReplyMeta: "You requested a reply",
      createdAtMeta: "Created",
      submitInProgress: "Submitting securely…",
      lookupInProgress: "Checking securely…",
      replyInProgress: "Sending…",
      turnstileUnavailable: "The human verification widget is unavailable. Refresh the page and try again.",
      completeTurnstile: "Please complete the human verification first.",
      submitFailed: "Could not submit the message. Please try again later.",
      lookupFailed: "Could not look up the message. Please try again later.",
      replyFailed: "Could not send the message. Please try again later.",
      requestFailed: "The request failed. Please try again later.",
      invalidSubmission: "The submitted details are invalid. Check them and try again.",
      captchaRejected: "Human verification failed. Please verify again.",
      captchaUnavailable: "Human verification is temporarily unavailable. Please try again later.",
      rateLimited: "Too many attempts. Please wait and try again.",
      invalidCredentials: "The message ID or lookup credential is incorrect.",
      conversationArchived: "This conversation is archived and cannot receive more messages.",
      invalidRequest: "The request format is invalid. Check your input and try again.",
      invalidMessage: "The message cannot be empty or exceed 10,000 characters.",
      requestCancelled: "The request was cancelled. Please try again.",
      archivedReply: "This conversation is archived and cannot receive more messages.",
      copied: "Copied. Keep it safe and do not share your lookup credential.",
      copyFailed: "Could not copy automatically. Press and hold to copy it manually.",
      printUnsupported: "Printing is not supported by this browser. Use the copy buttons to save your message ID and lookup credential."
    }
  };

  const languageLocales = { "zh-CN": "zh-CN", "zh-TW": "zh-TW", en: "en-US" };
  const apiErrorKeys = {
    invalid_submission: "invalidSubmission",
    turnstile_rejected: "captchaRejected",
    turnstile_unavailable: "captchaUnavailable",
    rate_limited: "rateLimited",
    invalid_credentials: "invalidCredentials",
    conversation_archived: "conversationArchived",
    invalid_request: "invalidRequest",
    invalid_message: "invalidMessage",
    unsupported_media_type: "invalidRequest",
    request_cancelled: "requestCancelled"
  };
  let language = "zh-CN";

  function hasLanguage(value) {
    return Object.prototype.hasOwnProperty.call(messages, value);
  }

  function t(key) {
    return messages[language][key] || messages["zh-CN"][key] || key;
  }

  function setLanguage(nextLanguage) {
    language = hasLanguage(nextLanguage) ? nextLanguage : "zh-CN";
    document.documentElement.lang = language;
    const brandName = language === "en"
      ? t("brandName")
      : document.documentElement.dataset.brandName || t("brandName");
    document.title = `${brandName} · ${t("pageTitle")}`;
    document.querySelectorAll("[data-i18n]").forEach((element) => {
      element.textContent = t(element.dataset.i18n);
    });
    const picker = document.getElementById("language-switch");
    picker.setAttribute("aria-label", t("languageLabel"));
    picker.querySelectorAll("button[data-lang]").forEach((button) => {
      const active = button.dataset.lang === language;
      button.classList.toggle("active", active);
      button.setAttribute("aria-pressed", String(active));
    });
    try {
      localStorage.setItem("huiyin-language", language);
    } catch {
      // Language switching remains available when storage is disabled.
    }
    document.dispatchEvent(new CustomEvent("huiyin-language-change", { detail: { language } }));
  }

  function formatDate(value) {
    const date = new Date(value);
    return Number.isNaN(date.getTime()) ? "" : date.toLocaleString(languageLocales[language]);
  }

  function apiErrorMessage(result, fallback = "requestFailed") {
    const key = apiErrorKeys[result?.error] || fallback;
    return t(key);
  }

  const picker = document.getElementById("language-switch");
  picker.querySelectorAll("button[data-lang]").forEach((button) => {
    button.addEventListener("click", () => setLanguage(button.dataset.lang));
  });
  let initialLanguage = "zh-CN";
  try {
    const savedLanguage = localStorage.getItem("huiyin-language");
    if (hasLanguage(savedLanguage)) initialLanguage = savedLanguage;
  } catch {
    // Use Simplified Chinese when storage is disabled.
  }
  setLanguage(initialLanguage);

  window.huiyinI18n = { t, formatDate, apiErrorMessage };
})();
