// A fixed page operation. The host appends a JSON argument, never user-supplied code.
function browserPage(op) {
  const result = (data) => JSON.stringify(data);
  try {
    const url = location.href;
    if (!/^https?:$/.test(location.protocol) || (op.url && op.url !== url))
      return result({ error: 'stale' });
    if (!document.body || document.readyState === 'loading') return result({ error: 'loading' });
    const visible = (el) => {
      const rect = el.getBoundingClientRect();
      if (rect.width <= 0 || rect.height <= 0) return false;
      if (el.closest('[inert],[hidden]')) return false;
      for (let cur = el; cur && cur.nodeType === 1; cur = cur.parentElement) {
        const style = getComputedStyle(cur);
        if (
          style.display === 'none' ||
          style.visibility !== 'visible' ||
          parseFloat(style.opacity) === 0
        )
          return false;
      }
      return true;
    };
    const sensitive = (el) => {
      const style = getComputedStyle(el);
      const masked = style.webkitTextSecurity && style.webkitTextSecurity !== 'none';
      if (masked) return true;
      return /password|one-time-code|\bt?otp\b|\b2fa\b|\bmfa\b|passcode|captcha|api.?key|access.?token|secret|cc-|cvv|cvc|card.?number|验证码|密码|银行卡|安全码/i.test(
        [
          el.type,
          el.autocomplete,
          el.name,
          el.id,
          el.placeholder,
          el.labels?.[0]?.innerText,
          el.getAttribute('aria-label'),
        ].join(' '),
      );
    };
    const auth = () =>
      Array.from(document.querySelectorAll('input,textarea,iframe')).some(
        (el) =>
          visible(el) &&
          (el.tagName === 'IFRAME'
            ? /captcha|challenge|login|sign.?in/i.test(el.src + ' ' + el.title)
            : el.type !== 'search' && sensitive(el)),
      ) ||
      (!(op.resumed && op.action === 'probe') &&
        (/扫码登录|扫码验证|请先登录|登录后继续|登录以继续|请完成验证|人机验证|扫描二维码登录|sign in to continue|log in to continue|scan (?:the )?qr code to (?:sign|log) in|verify (?:your identity|you are human)|enter (?:the )?verification code/i.test(
          document.body.innerText.slice(0, 5000),
        ) ||
          (/\/(?:login|signin|sign-in|oauth\/authorize)(?:[/?#]|$)/i.test(location.pathname) &&
            !!document.querySelector('form,input,canvas'))));
    if (auth() || op.action === 'handoff') {
      delete window.__nomiRefs;
      return result({ url, handoff: true });
    }
    if (op.action === 'probe') return result({ url });
    const rectOf = (el) => {
      const r = el.getBoundingClientRect();
      return {
        x: Math.round(r.x),
        y: Math.round(r.y),
        width: Math.round(r.width),
        height: Math.round(r.height),
      };
    };
    const flash = (el) => {
      try {
        const old = {
          outline: el.style.outline,
          outlineOffset: el.style.outlineOffset,
          transition: el.style.transition,
        };
        el.style.setProperty('outline', '2px solid #6ea8fe', 'important');
        el.style.setProperty('outline-offset', '3px', 'important');
        el.style.setProperty('transition', 'outline-color 120ms ease-in-out', 'important');
        let count = 0;
        const timer = setInterval(() => {
          count += 1;
          el.style.setProperty('outline-color', count % 2 ? 'transparent' : '#6ea8fe', 'important');
          if (count >= 6) {
            clearInterval(timer);
            el.style.outline = old.outline;
            el.style.outlineOffset = old.outlineOffset;
            el.style.transition = old.transition;
          }
        }, 140);
      } catch {}
    };
    const describe = (el) => ({
      options:
        el.localName === 'select'
          ? Array.from(el.options)
              .filter((option) => !option.matches(':disabled'))
              .slice(0, 30)
              .map((option) => option.label.slice(0, 80))
          : undefined,
      transfer: el.matches('input[type=file]')
        ? 'upload'
        : el.closest('a[download]')
          ? 'download'
          : undefined,
      tag: el.localName,
      role: el.getAttribute('role') || el.type || '',
      checked: el.type === 'checkbox' || el.type === 'radio' ? !!el.checked : undefined,
      label: (
        el.getAttribute('aria-label') ||
        el.labels?.[0]?.innerText ||
        el.placeholder ||
        el.innerText ||
        el.title ||
        ''
      )
        .trim()
        .replace(/\s+/g, ' ')
        .slice(0, 120),
      destination:
        el.closest('a[href]')?.href ||
        (el.formAction && el.hasAttribute('formaction') && el.formAction) ||
        el.form?.action ||
        '',
    });
    if (op.action === 'read') {
      const refs = new Map(),
        elements = [];
      for (const el of document.querySelectorAll(
        'a[href],button,input,textarea,select,[role=button],[role=link],summary',
      )) {
        if (!visible(el) || el.matches(':disabled,[aria-disabled=true]') || sensitive(el)) continue;
        const ref = '@' + op.snapshot + '-' + (elements.length + 1),
          info = describe(el);
        refs.set(ref, { el, info: JSON.stringify(info) });
        elements.push({
          ref,
          tag: info.tag,
          role: info.role,
          checked: info.checked,
          label: info.label,
          options: info.options,
          transfer: info.transfer,
          href: info.destination.split(/[?#]/)[0].slice(0, 300),
          rect: rectOf(el),
        });
        if (elements.length >= 100) break;
      }
      window.__nomiRefs = { url, refs };
      const text = document.body.innerText;
      return result({
        url,
        title: document.title.slice(0, 250),
        text: text.slice(op.offset || 0, (op.offset || 0) + op.limit),
        truncated: text.length > (op.offset || 0) + op.limit,
        elements,
      });
    }
    const entry = window.__nomiRefs?.refs.get(op.ref);
    const el = entry?.el;
    if (
      !el ||
      window.__nomiRefs.url !== url ||
      !el.isConnected ||
      entry.info !== JSON.stringify(describe(el)) ||
      !visible(el) ||
      el.matches(':disabled,[aria-disabled=true]')
    )
      return result({ error: 'stale' });
    if (sensitive(el) || el.matches('input[type=hidden]')) return result({ error: 'sensitive' });
    if (describe(el).transfer) {
      el.scrollIntoView({ block: 'center', behavior: 'instant' });
      delete window.__nomiRefs;
      return result({ url, handoff: true, transfer: describe(el).transfer });
    }
    if (op.action === 'inspect') return result({ url, target: describe(el), rect: rectOf(el) });
    if (JSON.stringify(describe(el)) !== op.expected || Date.now() > op.until)
      return result({ error: 'stale' });
    el.scrollIntoView({ block: 'center', inline: 'center', behavior: 'instant' });
    const rect = el.getBoundingClientRect();
    const top = document.elementFromPoint(rect.x + rect.width / 2, rect.y + rect.height / 2);
    if (!top || !el.contains(top)) return result({ error: 'obscured' });
    flash(el);
    delete window.__nomiRefs;
    if (op.action === 'click') el.click();
    else if (op.action === 'type' && el.localName === 'select') {
      const choices = Array.from(el.options).filter(
        (option) => option.label === op.text && !option.matches(':disabled'),
      );
      if (choices.length !== 1 || el.multiple || op.submit)
        return result({ error: 'unsupported_field' });
      el.selectedIndex = choices[0].index;
      el.dispatchEvent(new Event('input', { bubbles: true }));
      el.dispatchEvent(new Event('change', { bubbles: true }));
      if (!choices[0].selected) return result({ error: 'stale' });
    } else if (op.action === 'type') {
      if (
        el.readOnly ||
        !el.matches(
          'textarea,input:not([type]),input[type=text],input[type=search],input[type=email],input[type=tel],input[type=url],input[type=number]',
        )
      )
        return result({ error: 'unsupported_field' });
      const form = el.form;
      if (op.submit && !form) return result({ error: 'unsupported_field' });
      const proto =
        el.localName === 'textarea' ? HTMLTextAreaElement.prototype : HTMLInputElement.prototype;
      Object.getOwnPropertyDescriptor(proto, 'value').set.call(el, op.text);
      el.dispatchEvent(new Event('input', { bubbles: true }));
      el.dispatchEvent(new Event('change', { bubbles: true }));
      if (el.value !== op.text) return result({ error: 'stale' });
      if (op.submit) {
        if (
          !el.isConnected ||
          el.form !== form ||
          location.href !== url ||
          auth() ||
          JSON.stringify(describe(el)) !== op.expected ||
          !form.checkValidity()
        )
          return result({ error: 'stale' });
        form.requestSubmit();
      }
    } else return result({ error: 'stale' });
    return result({ done: true });
  } catch {
    return result({ error: 'stale' });
  }
}
