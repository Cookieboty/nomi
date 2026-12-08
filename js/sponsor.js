/*
 * withnomi.app 赞助者页面交互脚本：
 * - 精细指针设备上为 .sp-spotlight 卡片提供鼠标聚光灯追踪；
 * - 微信赞赏码点击放大灯箱与键盘无障碍支持（Esc 关闭并归还焦点）。
 */
(function () {
  "use strict";

  var reduced = window.matchMedia && window.matchMedia("(prefers-reduced-motion: reduce)").matches;
  var finePointer = window.matchMedia && window.matchMedia("(hover: hover) and (pointer: fine)").matches;

  if (!reduced && finePointer) {
    document.querySelectorAll(".sp-spotlight").forEach(function (card) {
      card.addEventListener("pointermove", function (ev) {
        var rect = card.getBoundingClientRect();
        card.style.setProperty("--mx", (ev.clientX - rect.left).toFixed(1) + "px");
        card.style.setProperty("--my", (ev.clientY - rect.top).toFixed(1) + "px");
      });
    });
  }

  var trigger = document.querySelector("[data-qr-zoom]");
  if (!trigger) return;

  var modal = null;
  var closeBtn = null;
  var modalImg = null;
  var modalQuote = null;
  var modalCap = null;

  function ensureModal() {
    if (modal) return;
    var terminal = trigger.closest(".sp-terminal");
    var closeEl = terminal && terminal.querySelector("[data-qr-close-text]");
    var closeLabel = (closeEl && closeEl.textContent) || "Close";

    modal = document.createElement("div");
    modal.className = "sp-qr-modal";
    modal.setAttribute("role", "dialog");
    modal.setAttribute("aria-modal", "true");
    modal.setAttribute("aria-hidden", "true");

    var dialog = document.createElement("div");
    dialog.className = "sp-qr-dialog";

    closeBtn = document.createElement("button");
    closeBtn.type = "button";
    closeBtn.className = "sp-qr-close";
    closeBtn.setAttribute("aria-label", closeLabel);
    closeBtn.innerHTML =
      '<svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" aria-hidden="true"><path d="M18 6 6 18M6 6l12 12"/></svg>';

    var frame = document.createElement("div");
    frame.className = "sp-qr-dialog-frame";
    modalImg = document.createElement("img");
    modalImg.width = 432;
    modalImg.height = 432;
    modalImg.alt = "";
    frame.appendChild(modalImg);

    modalQuote = document.createElement("p");
    modalQuote.className = "sp-qr-dialog-quote";

    modalCap = document.createElement("p");
    modalCap.className = "sp-qr-dialog-cap";

    dialog.appendChild(closeBtn);
    dialog.appendChild(frame);
    dialog.appendChild(modalQuote);
    dialog.appendChild(modalCap);
    modal.appendChild(dialog);
    document.body.appendChild(modal);

    closeBtn.addEventListener("click", closeModal);
    modal.addEventListener("click", function (ev) {
      if (ev.target === modal) closeModal();
    });
    document.addEventListener("keydown", function (ev) {
      if (ev.key === "Escape" && modal.classList.contains("is-open")) {
        closeModal();
      }
    });
  }

  function openModal() {
    ensureModal();
    var img = trigger.querySelector("img");
    var terminal = trigger.closest(".sp-terminal");
    var quote = terminal && terminal.querySelector(".sp-qr-quote");
    var cap = terminal && terminal.querySelector(".sp-qr-cap");

    if (img) {
      modalImg.src = img.currentSrc || img.src;
      modalImg.alt = img.alt || "";
    }
    modalQuote.textContent = quote ? quote.textContent : "";
    modalCap.textContent = cap ? cap.textContent : "";
    if (cap && cap.textContent) {
      modal.setAttribute("aria-label", cap.textContent);
    }

    modal.setAttribute("aria-hidden", "false");
    modal.classList.add("is-open");
    closeBtn.focus();
  }

  function closeModal() {
    if (!modal || !modal.classList.contains("is-open")) return;
    modal.classList.remove("is-open");
    modal.setAttribute("aria-hidden", "true");
    trigger.focus();
  }

  trigger.addEventListener("click", openModal);
})();
