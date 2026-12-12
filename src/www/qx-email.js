export function mount(root, { signal }) {
  const $ = id => root.getElementById(id);
  const form = $('email-form'), fields = form.elements;
  const zh = (document.cookie.match(/(?:^|; )PARAGLIDE_LOCALE=([^;]+)/)?.[1] || navigator.language).startsWith('zh');
  const t = (cn, en) => zh ? cn : en;
  const endpoint = '/admin/api/v1/notification-channels';
  let rows = [], row, saved, events, busy = false;
  document.title = 'USDT-QX · ' + t('邮件通知', 'Email notifications');
  if (!zh) for (const el of root.querySelectorAll('[data-en]')) el.textContent = el.dataset.en;
  fields.username.placeholder = t('默认使用发件邮箱', 'Defaults to the sender address');

  function notice(text, error = false) {
    if (signal.aborted) return;
    $('notice').textContent = text;
    $('notice').dataset.error = String(error);
  }

  async function api(path, method = 'GET', body) {
    const login = () => {
      location.replace('/sign-in?redirect=' + encodeURIComponent('/settings/notifications'));
      throw Error(t('请重新登录。', 'Please sign in again.'));
    };
    let token;
    try {
      const cookie = document.cookie.split('; ').find(s => s.startsWith('access_token='));
      token = JSON.parse(decodeURIComponent(cookie?.slice(13) || '""'));
    } catch { login(); }
    if (!token) login();
    const response = await fetch(endpoint + path, {
      method, signal, cache: 'no-store', headers: { Authorization: `Bearer ${token}`, 'Content-Type': 'application/json' },
      body: body === undefined ? undefined : JSON.stringify(body),
    });
    signal.throwIfAborted();
    if (response.status === 401) login();
    if (response.status === 429) throw Error(t('发送太频繁，请稍后再试。', 'Too many requests. Try again shortly.'));
    const result = await response.json();
    signal.throwIfAborted();
    if (!response.ok || result.status_code !== 200) {
      const messages = {
        10036: t('请检查邮箱、SMTP 配置和授权码。', 'Check the email addresses, SMTP settings and app password.'),
        10047: t('无法建立加密连接，请检查服务器、端口和加密方式。', 'Secure connection failed. Check the host, port and encryption.'),
        10048: t('邮箱验证失败，请检查发件账号和授权码。', 'Authentication failed. Check the SMTP username and app password.'),
        10049: t('邮件服务器未接受邮件，请检查发件和收件邮箱。', 'Message rejected. Check the sender and recipients.'),
      };
      throw Error(messages[result.status_code] || t('操作失败，请稍后重试。', 'Request failed. Please try again.'));
    }
    return result.data;
  }

  function config() {
    const from = fields.from.value.trim();
    return {
      smtp_host: fields.smtp_host.value.trim().toLowerCase(), smtp_port: fields.smtp_port.valueAsNumber,
      security: fields.security.value, username: fields.username.value.trim() || from,
      from, to: fields.to.value.trim(),
    };
  }

  function sync() {
    const draft = config();
    const sameAccount = saved.password_configured &&
      ['smtp_host', 'smtp_port', 'security', 'username'].every(key => draft[key] === saved[key]);
    fields.password.required = !sameAccount;
    fields.password.placeholder = sameAccount
      ? t('已保存，留空不修改', 'Saved. Leave blank to keep.')
      : t('填写邮箱的 SMTP 授权码', 'Enter the SMTP app password');
    const edited = !row || !!fields.password.value || Object.keys(draft).some(k => draft[k] !== saved[k]) ||
      fields.enabled.checked !== row.enabled || fields.pay_success.checked !== !!events.pay_success;
    $('test').disabled = busy || edited || !sameAccount;
    $('fields').disabled = busy;
    $('channel').disabled = busy || edited;
    $('status').textContent = edited && (row || form.matches(':focus-within')) ? t('未保存', 'Unsaved changes')
      : !row ? t('尚未配置', 'Not configured')
      : row.enabled && events.pay_success ? t('收款邮件已开启', 'Payment emails on') : t('收款邮件已关闭', 'Payment emails off');
    $('status').dataset.state = !edited && row?.enabled && events.pay_success ? 'ok' : '';
  }

  const parse = value => typeof value === 'string' ? JSON.parse(value) : value;
  function render(current) {
    row = current;
    saved = parse(row?.config) || {};
    events = parse(row?.events) || { pay_success: true };
    form.reset();
    $('channel').value = row?.id || '';
    for (const key of ['from', 'to', 'smtp_host', 'smtp_port', 'security', 'username']) {
      if (saved[key]) fields[key].value = saved[key];
    }
    fields.enabled.checked = !!row?.enabled;
    fields.pay_success.checked = !!events.pay_success;
    fields.password.value = '';
    notice('');
    sync();
  }

  $('channel').onchange = () => render(rows.find(item => String(item.id) === $('channel').value));
  form.oninput = event => {
    if (event.target === $('channel')) return;
    if (event.target === fields.security && ['465', '587'].includes(fields.smtp_port.value)) {
      fields.smtp_port.value = fields.security.value === 'tls' ? '465' : '587';
    }
    notice('');
    sync();
  };
  form.onsubmit = async event => {
    event.preventDefault();
    if (busy || $('fields').disabled) return;
    const draft = config();
    const payload = { enabled: fields.enabled.checked };
    if (!row || fields.pay_success.checked !== !!events.pay_success) {
      payload.events = { ...events, pay_success: fields.pay_success.checked };
    }
    if (!row || fields.password.value || Object.keys(draft).some(k => draft[k] !== saved[k])) {
      payload.config = { ...draft };
      if (fields.password.value) payload.config.password = fields.password.value;
    }
    busy = true;
    sync();
    notice(t('正在保存…', 'Saving…'));
    try {
      if (row) {
        await api('/' + row.id, 'PATCH', payload);
        row.enabled = payload.enabled;
        row.events = payload.events || events;
        row.config = { ...draft, password_configured: true };
      } else {
        row = await api('', 'POST', { type: 'email', name: 'Email', ...payload });
        rows.push(row);
      }
      render(row);
      notice(t('邮件设置已保存。', 'Email settings saved.'));
    } catch (error) {
      notice(error.message, true);
    } finally {
      busy = false;
      if (!signal.aborted) sync();
    }
  };
  $('test').onclick = async () => {
    if (busy || !row || $('test').disabled) return;
    busy = true;
    sync();
    notice(t('正在发送测试邮件…', 'Sending test email…'));
    try {
      await api(`/${row.id}/test`, 'POST', {});
      notice(t('邮件服务器已接受测试邮件，请查收。', 'Test email accepted by the mail server. Check your inbox.'));
    } catch (error) {
      notice(error.message, true);
    } finally {
      busy = false;
      if (!signal.aborted) sync();
    }
  };
  const clearSecret = () => { fields.password.value = ''; };
  window.addEventListener('pagehide', clearSecret, { signal });
  signal.addEventListener('abort', clearSecret, { once: true });
  (async () => {
    try {
      rows = await api('?type=email') || [];
      if (rows.length > 1) {
        $('channel-field').hidden = false;
        for (const item of rows) $('channel').add(new Option(`${item.name} #${item.id}`, item.id));
      }
      render(rows[0]);
    } catch {
      if (signal.aborted) return;
      $('status').textContent = t('读取失败', 'Unavailable');
      notice(t('邮件设置读取失败，请刷新重试。', 'Could not load email settings. Please refresh.'), true);
    }
  })();
}
