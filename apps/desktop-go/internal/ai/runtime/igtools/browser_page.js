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
    const fireKey = (target, type, key, code, keyCode) => {
      try {
        target.dispatchEvent(
          new KeyboardEvent(type, {
            key,
            code,
            keyCode,
            which: keyCode,
            bubbles: true,
            cancelable: true,
          }),
        );
      } catch {}
    };
    const overlaySelector =
      '[role=dialog],[role=listbox],[role=menu],[role=tree],.ant-picker-dropdown,.ant-select-dropdown,.ant-dropdown,.ant-modal-wrap,.ant-drawer-content-wrapper,.el-picker-panel,.el-select-dropdown,[data-radix-popper-content-wrapper]';
    const inOverlay = (el) => {
      const overlay = el.closest(overlaySelector);
      return !!overlay && visible(overlay);
    };
    const inViewport = (r) => {
      const vh = window.innerHeight || document.documentElement.clientHeight || 0;
      const vw = window.innerWidth || document.documentElement.clientWidth || 0;
      return r.bottom > 0 && r.top < vh && r.right > 0 && r.left < vw;
    };
    const interactiveSelector = [
      'a[href]',
      'button',
      'input',
      'textarea',
      'select',
      '[role=button]',
      '[role=link]',
      '[role=tab]',
      '[role=menuitem]',
      '[role=menuitemcheckbox]',
      '[role=menuitemradio]',
      '[role=option]',
      '[role=checkbox]',
      '[role=radio]',
      '[role=switch]',
      '[role=combobox]',
      '[role=treeitem]',
      'summary',
      'td.ant-picker-cell:not(.ant-picker-cell-disabled)',
      '.ant-select-item-option:not(.ant-select-item-option-disabled)',
      '.el-date-table td.available',
      '.el-select-dropdown__item:not(.is-disabled)',
      '[data-radix-collection-item]',
    ].join(',');
    const describe = (el) => {
      const isCalendarCell = el.matches('td.ant-picker-cell,.el-date-table td');
      const labelSrc = isCalendarCell
        ? el.getAttribute('aria-label') || el.title || el.innerText || ''
        : el.getAttribute('aria-label') ||
          el.labels?.[0]?.innerText ||
          el.placeholder ||
          el.innerText ||
          el.title ||
          '';
      const showValue =
        (el.localName === 'input' &&
          el.type !== 'hidden' &&
          el.type !== 'checkbox' &&
          el.type !== 'radio' &&
          el.type !== 'file') ||
        el.localName === 'textarea' ||
        el.localName === 'select';
      const rawValue = showValue && el.value != null ? String(el.value).slice(0, 120) : '';
      return {
        options:
          el.localName === 'select'
            ? Array.from(el.options)
                .filter((option) => !option.matches(':disabled'))
                .slice(0, 30)
                .map((option) => option.label.slice(0, 80))
            : undefined,
        transfer: el.matches('input[type=file]') ? 'upload' : undefined,
        tag: el.localName,
        role: el.getAttribute('role') || el.type || '',
        checked:
          el.type === 'checkbox' || el.type === 'radio'
            ? !!el.checked
            : el.getAttribute('aria-checked') === 'true'
              ? true
              : el.getAttribute('aria-checked') === 'false'
                ? false
                : undefined,
        value: rawValue || undefined,
        label: labelSrc.trim().replace(/\s+/g, ' ').slice(0, 120),
        destination:
          el.closest('a[href]')?.href ||
          (el.formAction && el.hasAttribute('formaction') && el.formAction) ||
          el.form?.action ||
          '',
      };
    };
    const findScroller = () => {
      const root = document.scrollingElement || document.documentElement;
      if (root && root.scrollHeight > root.clientHeight + 20) {
        const bodyOverflow = getComputedStyle(document.body).overflowY;
        const docOverflow = getComputedStyle(document.documentElement).overflowY;
        if (bodyOverflow !== 'hidden' && docOverflow !== 'hidden') return root;
      }
      let best = null;
      let bestArea = 0;
      for (const c of document.querySelectorAll('main,section,div,article,[role=main]')) {
        if (c.scrollHeight <= c.clientHeight + 20) continue;
        const st = getComputedStyle(c);
        if (!/(auto|scroll|overlay)/.test(st.overflowY)) continue;
        const r = c.getBoundingClientRect();
        if (r.width < 120 || r.height < 120) continue;
        const area = r.width * r.height;
        if (area > bestArea) {
          bestArea = area;
          best = c;
        }
      }
      return best || root;
    };
    if (op.action === 'scroll') {
      if (op.dismissPopup) {
        const active = document.activeElement || document.body;
        fireKey(active, 'keydown', 'Escape', 'Escape', 27);
        fireKey(active, 'keyup', 'Escape', 'Escape', 27);
        fireKey(document, 'keydown', 'Escape', 'Escape', 27);
        fireKey(document, 'keyup', 'Escape', 'Escape', 27);
      }
      if (op.ref) {
        const target =
          window.__nomiRefs?.url === url ? window.__nomiRefs.refs.get(op.ref)?.el : null;
        if (target && target.isConnected) {
          target.scrollIntoView({ block: 'center', inline: 'nearest', behavior: 'instant' });
          const scroller = findScroller();
          return result({
            done: true,
            url,
            dismissed: !!op.dismissPopup,
            scrollTop: Math.round(scroller?.scrollTop || 0),
            maxScroll: Math.max(
              0,
              Math.round((scroller?.scrollHeight || 0) - (scroller?.clientHeight || 0)),
            ),
            clientHeight: Math.round(scroller?.clientHeight || 0),
          });
        }
      }
      const scroller = findScroller();
      const ch = Math.max(120, Math.round(scroller?.clientHeight || window.innerHeight || 600));
      const amount =
        Number.isFinite(op.amount) && op.amount > 0
          ? Math.min(op.amount, 10000)
          : Math.round(ch * 0.8);
      const maxScroll = Math.max(0, Math.round((scroller?.scrollHeight || 0) - ch));
      let nextTop = scroller?.scrollTop || 0;
      switch (op.direction || 'down') {
        case 'up':
          nextTop = Math.max(0, nextTop - amount);
          break;
        case 'top':
          nextTop = 0;
          break;
        case 'bottom':
          nextTop = maxScroll;
          break;
        default:
          nextTop = Math.min(maxScroll, nextTop + amount);
          break;
      }
      if (scroller) {
        scroller.scrollTop = nextTop;
      } else {
        window.scrollTo(0, nextTop);
      }
      return result({
        done: true,
        url,
        dismissed: !!op.dismissPopup,
        scrollTop: Math.round(scroller?.scrollTop ?? nextTop),
        maxScroll,
        clientHeight: ch,
      });
    }
    if (op.action === 'read') {
      const candidates = [];
      let order = 0;
      for (const el of document.querySelectorAll(interactiveSelector)) {
        if (!visible(el) || el.matches(':disabled,[aria-disabled=true]') || sensitive(el)) continue;
        const r = el.getBoundingClientRect();
        const tier = inOverlay(el) ? 0 : inViewport(r) ? 1 : 2;
        candidates.push({ el, tier, order: order++, rect: r });
      }
      candidates.sort((a, b) => a.tier - b.tier || a.order - b.order);
      const totalElements = candidates.length;
      const elOffset = Math.max(0, op.elementOffset || 0);
      const pageSize = 200;
      const slice = candidates.slice(elOffset, elOffset + pageSize);
      const refs = new Map(),
        elements = [];
      for (const item of slice) {
        const el = item.el;
        const ref = '@' + op.snapshot + '-' + (elements.length + 1),
          info = describe(el);
        refs.set(ref, { el, info: JSON.stringify(info) });
        elements.push({
          ref,
          tag: info.tag,
          role: info.role,
          checked: info.checked,
          value: info.value,
          label: info.label,
          options: info.options,
          transfer: info.transfer,
          href: info.destination.split(/[?#]/)[0].slice(0, 300),
          rect: rectOf(el),
        });
      }
      window.__nomiRefs = { url, refs };
      const text = document.body.innerText;
      const offset = op.offset || 0;
      const limit = op.limit || 12000;
      return result({
        url,
        title: document.title.slice(0, 250),
        text: text.slice(offset, offset + limit),
        truncated: text.length > offset + limit,
        totalElements,
        hasMoreElements: totalElements > elOffset + elements.length,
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
    const covers =
      top &&
      (el.contains(top) ||
        top.contains(el) ||
        (el.labels && Array.from(el.labels).some((l) => l.contains(top))));
    if (!covers) return result({ error: 'obscured' });
    flash(el);
    delete window.__nomiRefs;
    if (op.action === 'click') {
      el.click();
      return result({ done: true });
    }
    if (op.action === 'type' && el.localName === 'select') {
      const choices = Array.from(el.options).filter(
        (option) => option.label === op.text && !option.matches(':disabled'),
      );
      if (choices.length !== 1 || el.multiple || op.submit)
        return result({ error: 'unsupported_field' });
      el.selectedIndex = choices[0].index;
      el.dispatchEvent(new Event('input', { bubbles: true }));
      el.dispatchEvent(new Event('change', { bubbles: true }));
      if (!choices[0].selected) return result({ error: 'stale' });
      return result({ done: true, actualValue: String(el.value ?? '').slice(0, 120) });
    }
    if (op.action === 'type') {
      if (
        el.readOnly ||
        !el.matches(
          'textarea,input:not([type]),input[type=text],input[type=search],input[type=email],input[type=tel],input[type=url],input[type=number],input[type=date],input[type=datetime-local],input[type=month],input[type=time]',
        )
      )
        return result({ error: 'unsupported_field' });
      const form = el.form;
      const inWidget = !!el.closest('.ant-picker,.el-date-editor,[role=combobox]');
      el.focus();
      const prev = el.value;
      const proto =
        el.localName === 'textarea' ? HTMLTextAreaElement.prototype : HTMLInputElement.prototype;
      Object.getOwnPropertyDescriptor(proto, 'value').set.call(el, op.text);
      if (el._valueTracker) {
        try {
          el._valueTracker.setValue(prev);
        } catch {}
      }
      try {
        el.dispatchEvent(
          new InputEvent('input', { bubbles: true, data: op.text, inputType: 'insertText' }),
        );
      } catch {
        el.dispatchEvent(new Event('input', { bubbles: true }));
      }
      el.dispatchEvent(new Event('change', { bubbles: true }));
      if (op.submit) {
        if (!el.isConnected || location.href !== url || auth()) return result({ error: 'stale' });
        if (form && !inWidget && el.form === form) {
          if (!form.checkValidity()) return result({ error: 'stale' });
          form.requestSubmit();
        } else {
          fireKey(el, 'keydown', 'Enter', 'Enter', 13);
          fireKey(el, 'keypress', 'Enter', 'Enter', 13);
          fireKey(el, 'keyup', 'Enter', 'Enter', 13);
          el.blur();
        }
      }
      return result({ done: true, actualValue: String(el.value ?? '').slice(0, 120) });
    }
    return result({ error: 'stale' });
  } catch {
    return result({ error: 'stale' });
  }
}
