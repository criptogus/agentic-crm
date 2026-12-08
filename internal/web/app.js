// Owner console: approve or reject the exact text of outbound messages, and see
// the pipeline. Every data call goes through the scoped tools API; in a policy
// workspace the owner's approval key travels as a bearer token and stays in
// sessionStorage for this tab only.
const $ = s => document.querySelector(s);
const esc = s => String(s ?? '').replace(/[&<>"']/g, c => ({'&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;'}[c]));
const T = {
  en: {
    retry: 'Try again', network_error: 'Connection failed. Check the service and try again.', previous: 'Previous', next: 'Next', loading: 'Loading…', page: 'Page', console: 'OWNER CONSOLE', nav_approvals: 'Approvals', nav_pipeline: 'Pipeline', nav_messages: 'Messages', nav_report: 'Report', logout: 'Sign out',
    report_title: 'Report.', report_sub: 'The last 7 days, in plain words.', late: 'Late promises', due_soon: 'Next steps due', waiting: 'Waiting for you', none: 'None.',
    login_title: 'Paste your owner approval key', login_help: 'Setup created it for you (tokens/owner.token in the workspace). It stays in this browser tab only. Never give it to an agent.',
    login_label: 'Owner key', login_button: 'Open console', footer: 'AI agents work through MCP. You decide what goes out.',
    bad_key: 'This key was not accepted.', connecting: 'Connecting to workspace…',
    mode_approval: 'Approval mode: a person approves each message', mode_autonomous: 'Autonomous mode: agents send on their own',
    approvals_title: 'Messages waiting for you.', approvals_sub: 'Agents cannot send these until you approve the exact text below.',
    approvals_auto: 'Autonomous mode is on, so only channels set to always ask wait here.',
    none_pending: 'Nothing is waiting for your approval.', approve: 'Approve', reject: 'Reject', note: 'Note (optional)',
    to: 'To', via: 'Channel', deal: 'Opportunity', why: 'Why the agent wants to send it', expires: 'Expires',
    approved: 'Approved. The agent can now send it once.', rejected: 'Rejected. It will not be sent.',
    pipeline_title: 'Pipeline.', pipeline_sub: 'Opportunities your agents are working.', none_deals: 'No opportunities yet.',
    no_next: 'No next action recorded', messages_title: 'Messages.', messages_sub: 'What agents planned, what you approved and what was delivered.',
    none_messages: 'No messages yet.', unlinked: 'Unlinked',
    state: {awaiting_approval: 'Waiting for you', ready: 'Ready to send', scheduled: 'Scheduled', dispatched: 'Sending', delivered: 'Delivered', failed: 'Failed', unknown: 'Outcome unknown', rejected: 'Rejected', cancelled: 'Cancelled', expired: 'Expired'}
  },
  'pt-BR': {
    retry: 'Tentar novamente', network_error: 'Falha de conexão. Verifique o serviço e tente novamente.', previous: 'Anterior', next: 'Próxima', loading: 'Carregando…', page: 'Página', console: 'PAINEL DO DONO', nav_approvals: 'Aprovações', nav_pipeline: 'Funil', nav_messages: 'Mensagens', nav_report: 'Relatório', logout: 'Sair',
    report_title: 'Relatório.', report_sub: 'Os últimos 7 dias, em palavras simples.', late: 'Promessas atrasadas', due_soon: 'Próximos passos vencendo', waiting: 'Esperando você', none: 'Nenhum.',
    login_title: 'Cole sua chave de aprovação', login_help: 'A instalação criou essa chave para você (tokens/owner.token na pasta do CRM). Ela fica só nesta aba do navegador. Nunca entregue a um agente.',
    login_label: 'Chave do dono', login_button: 'Abrir painel', footer: 'Os agentes trabalham pelo MCP. Você decide o que sai.',
    bad_key: 'Essa chave não foi aceita.', connecting: 'Conectando ao CRM…',
    mode_approval: 'Modo aprovação: uma pessoa aprova cada mensagem', mode_autonomous: 'Modo autônomo: os agentes enviam sozinhos',
    approvals_title: 'Mensagens esperando por você.', approvals_sub: 'Os agentes só podem enviar depois que você aprovar o texto exato abaixo.',
    approvals_auto: 'O modo autônomo está ligado, então só esperam aqui os canais marcados para sempre perguntar.',
    none_pending: 'Nada esperando sua aprovação.', approve: 'Aprovar', reject: 'Recusar', note: 'Observação (opcional)',
    to: 'Para', via: 'Canal', deal: 'Oportunidade', why: 'Por que o agente quer enviar', expires: 'Expira em',
    approved: 'Aprovada. O agente pode enviar uma vez.', rejected: 'Recusada. Não será enviada.',
    pipeline_title: 'Funil.', pipeline_sub: 'Oportunidades em que seus agentes estão trabalhando.', none_deals: 'Nenhuma oportunidade ainda.',
    no_next: 'Sem próximo passo registrado', messages_title: 'Mensagens.', messages_sub: 'O que os agentes planejaram, o que você aprovou e o que foi entregue.',
    none_messages: 'Nenhuma mensagem ainda.', unlinked: 'Sem vínculo',
    state: {awaiting_approval: 'Esperando você', ready: 'Pronta para enviar', scheduled: 'Agendada', dispatched: 'Enviando', delivered: 'Entregue', failed: 'Falhou', unknown: 'Resultado incerto', rejected: 'Recusada', cancelled: 'Cancelada', expired: 'Expirada'}
  }
};
let lang = 'en', view = 'approvals', caps = null, token = '', offset = 0, renderEpoch = 0;
const pageSize = 5;
try { token = sessionStorage.getItem('crm-owner-key') || '' } catch {}
const t = k => (T[lang] && T[lang][k]) || T.en[k] || k;
const stateLabel = s => (T[lang].state || {})[s] || T.en.state[s] || s;

async function tool(name, args) {
  const headers = {'Content-Type': 'application/json'};
  if (token) headers.Authorization = 'Bearer ' + token;
  let r;
  try { r = await fetch('/api/tools/' + name, {method: 'POST', headers, body: JSON.stringify(args || {})}) } catch { throw Error(t('network_error')) }
  if (r.status === 401) { const e = Error(t('bad_key')); e.auth = true; throw e }
  let v; try { v = await r.json() } catch { throw Error('Response unavailable. Try again.') }
  if (!v.ok) throw Error((v.error && v.error.message) || 'Operation failed.');
  return v.data;
}
const items = d => (d && d.items) || [];
const key = p => p + '-' + Date.now() + '-' + Math.random().toString(36).slice(2, 8);

function translate() {
  document.documentElement.lang = lang === 'pt-BR' ? 'pt-BR' : 'en-US';
  document.querySelectorAll('[data-t]').forEach(el => { el.textContent = t(el.dataset.t) });
}
function fail(e) { $('#app').hidden = false; $('#error').hidden = false; $('#error').textContent = e.message; const retry = document.createElement('button'); retry.textContent = t('retry'); retry.onclick = () => caps ? render() : start(); $('#error').append(document.createElement('br'), retry); $('#error').focus() }
function notice(msg) { $('#notice').textContent = msg; setTimeout(() => { if ($('#notice').textContent === msg) $('#notice').textContent = '' }, 6000) }

async function start() {
  translate();
  $('#mode').textContent = t('connecting');
  try {
    caps = await tool('crm_status', {section: 'capabilities'});
  } catch (e) {
    if (e.auth) return showLogin(token ? e.message : '');
    return fail(e);
  }
  lang = T[caps.owner_language] ? caps.owner_language : 'en';
  translate();
  const mode = (caps.approval_policy && caps.approval_policy.mode) || 'approval';
  $('#mode').textContent = t('mode_' + mode);
  $('#mode-label').textContent = mode === 'autonomous' ? t('mode_autonomous') : t('mode_approval');
  $('#login').hidden = true; $('#app').hidden = false; $('#logout').hidden = !token;
  render();
}
function showLogin(err) {
  $('#app').hidden = true; $('#login').hidden = false; $('#mode').textContent = '';
  $('#login-error').textContent = err || '';
  $('#token').focus();
}
$('#login-form').onsubmit = e => {
  e.preventDefault();
  token = $('#token').value.trim();
  try { sessionStorage.setItem('crm-owner-key', token) } catch {}
  $('#token').value = '';
  start();
};
$('#logout').onclick = () => { token = ''; try { sessionStorage.removeItem('crm-owner-key') } catch {}; showLogin('') };
document.querySelectorAll('nav button').forEach(b => b.onclick = () => { view = b.dataset.view; offset = 0; $('#notice').textContent = ''; render() });

async function render() {
  const epoch = ++renderEpoch, selected = view;
  const labels = {approvals: ['approvals_title','approvals_sub'], pipeline: ['pipeline_title','pipeline_sub'], messages: ['messages_title','messages_sub'], report: ['report_title','report_sub']};
  heading(t(labels[selected][0]), t(labels[selected][1]));
  document.querySelectorAll('nav button').forEach(b => b.classList.toggle('active', b.dataset.view === selected));
  $('#error').hidden = true;
  $('#pager').hidden = true;
  $('#content').setAttribute('aria-busy', 'true');
  $('#content').textContent = t('loading');
  try {
    const pending = await tool('crm_actions', {op: 'list', state: 'awaiting_approval', limit: 1, output: {fields: ['total']}});
    if (epoch !== renderEpoch) return;
    $('#pending-count').textContent = String(pending.total || 0).padStart(2, '0');
    if (selected === 'report') {
      const data = await tool('crm_reports', {kind: 'owner', days: 7});
      if (epoch === renderEpoch) report(data);
      return;
    }
    let data;
    if (selected === 'pipeline') {
      data = await tool('crm_list_opportunities', {limit: pageSize, offset, output: {fields: ['items.id', 'items.title', 'items.stage', 'items.currency', 'items.amount_minor', 'items.next_action', 'items.due', 'items.owner', 'total', 'next_offset'], max_bytes: 131072}});
      if (epoch !== renderEpoch) return;
      pipeline(items(data));
    } else {
      data = await tool('crm_actions', {op: 'list', ...(selected === 'approvals' ? {state: 'awaiting_approval'} : {}), limit: pageSize, offset, output: {fields: ['items.id','items.state','items.payload','items.payload_hash','items.approval_expires_at','items.updated_at','total','next_offset'], max_bytes: 131072}});
      if (epoch !== renderEpoch) return;
      const ids = [...new Set(items(data).map(a => a.payload && a.payload.opportunity_id).filter(Boolean))];
      const deals = ids.length ? await tool('crm_list_opportunities', {ids, limit: pageSize, output: {fields: ['items.id','items.title']}}) : {items: []};
      if (epoch !== renderEpoch) return;
      const titles = Object.fromEntries(items(deals).map(d => [d.id, d.title]));
      if (selected === 'approvals') approvals(items(data), titles); else messages(items(data), titles);
    }
    $('#pager').hidden = false;
    $('#page-label').textContent = t('page') + ' ' + (Math.floor(offset / pageSize) + 1);
    $('#previous').textContent = t('previous'); $('#next').textContent = t('next');
    $('#previous').disabled = offset === 0; $('#next').disabled = data.next_offset == null;
    $('#previous').onclick = () => { offset = Math.max(0, offset - pageSize); render() };
    $('#next').onclick = () => { if (data.next_offset != null) { offset = data.next_offset; render() } };
  } catch (e) {
    if (epoch !== renderEpoch) return;
    $('#content').textContent = '';
    e.auth ? showLogin(e.message) : fail(e);
  } finally {
    if (epoch === renderEpoch) $('#content').removeAttribute('aria-busy');
  }
}
function heading(title, sub) { $('#title').textContent = title; $('#subtitle').textContent = sub }

function messageCard(a, titles, withButtons) {
  const p = a.payload || {};
  return `<article class="card"><span class="tag">${esc(stateLabel(a.state))} · ${esc(p.channel)}</span>
    <h3>${esc(t('to'))}: ${esc(p.recipient)}</h3>
    <p>${esc(t('deal'))}: ${esc(titles[p.opportunity_id] || t('unlinked'))}</p>
    ${p.subject ? `<p><strong>${esc(p.subject)}</strong></p>` : ''}<pre>${esc(p.body)}</pre>
    ${p.rationale ? `<p>${esc(t('why'))}: ${esc(p.rationale)}</p>` : ''}
    ${a.approval_expires_at && withButtons ? `<p class="source">${esc(t('expires'))}: ${esc(new Date(a.approval_expires_at).toLocaleString(lang))}</p>` : ''}
    ${withButtons ? `<label>${esc(t('note'))}<input data-note="${esc(a.id)}" maxlength="500"></label>
    <div class="actions"><button class="primary" data-decide="approve" data-id="${esc(a.id)}" data-hash="${esc(a.payload_hash)}">${esc(t('approve'))}</button>
    <button data-decide="reject" data-id="${esc(a.id)}" data-hash="${esc(a.payload_hash)}">${esc(t('reject'))}</button></div>` : ''}</article>`;
}
function approvals(list, titles) {
  const auto = caps && caps.approval_policy && caps.approval_policy.mode === 'autonomous';
  heading(t('approvals_title'), auto ? t('approvals_auto') : t('approvals_sub'));
  $('#content').innerHTML = list.length ? '<div class="grid">' + list.map(a => messageCard(a, titles, true)).join('') + '</div>' : `<div class="card empty">${esc(t('none_pending'))}</div>`;
  document.querySelectorAll('[data-decide]').forEach(b => b.onclick = async () => {
    b.disabled = true;
    const decision = b.dataset.decide;
    const typed = (document.querySelector(`[data-note="${CSS.escape(b.dataset.id)}"]`) || {}).value || '';
    try {
      await tool('crm_actions', {op: 'approve', key: key('owner-' + decision), approve: {action_id: b.dataset.id, payload_hash: b.dataset.hash, decision, note: typed.trim() || 'Decided by the owner in the owner console'}});
      notice(decision === 'approve' ? t('approved') : t('rejected'));
      render();
    } catch (e) { b.disabled = false; e.auth ? showLogin(e.message) : fail(e) }
  });
}
function pipeline(deals) {
  heading(t('pipeline_title'), t('pipeline_sub'));
  if (!deals.length) { $('#content').innerHTML = `<div class="card empty">${esc(t('none_deals'))}</div>`; return }
  const stages = [...new Set(deals.map(d => d.stage))];
  $('#content').innerHTML = '<div class="board">' + stages.map(stage => {
    const ds = deals.filter(d => d.stage === stage);
    return `<section class="column"><h2>${esc(stage)}<span>${ds.length}</span></h2>${ds.map(d => `<article class="card"><h3>${esc(d.title)}</h3><p>${esc(d.currency)} ${((d.amount_minor || 0) / 100).toLocaleString(lang, {minimumFractionDigits: 2})}</p><p>${esc(d.next_action || t('no_next'))}${d.due ? ' · ' + esc(d.due) : ''}</p>${d.owner ? `<p class="source">${esc(d.owner)}</p>` : ''}</article>`).join('')}</section>`;
  }).join('') + '</div>';
}
function messages(list, titles) {
  heading(t('messages_title'), t('messages_sub'));
  list.sort((a, b) => String(b.updated_at).localeCompare(String(a.updated_at)));
  $('#content').innerHTML = list.length ? '<div class="grid">' + list.map(a => messageCard(a, titles, false)).join('') + '</div>' : `<div class="card empty">${esc(t('none_messages'))}</div>`;
}
function report(r) {
  heading(t('report_title'), t('report_sub'));
  const list = (label, rows) => `<article class="card"><h3>${esc(label)}</h3>${rows.length ? '<ul>' + rows.map(x => `<li>${esc(x.opportunity ? x.opportunity + ': ' : '')}${esc(x.what)}${x.due ? ' · ' + esc(x.due.slice(0, 10)) : ''}</li>`).join('') + '</ul>' : `<p>${esc(t('none'))}</p>`}</article>`;
  $('#content').innerHTML = `<article class="card wide"><pre>${esc(r.text)}</pre></article><div class="grid">${list(t('waiting'), r.waiting_for_you)}${list(t('late'), r.late_promises)}${list(t('due_soon'), r.next_actions_due)}</div>`;
}
start();
