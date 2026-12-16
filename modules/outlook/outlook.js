// One script for every step of the module (input.step says which).
var API = 'https://graph.microsoft.com/v1.0/me';
var FIELDS = 'id,conversationId,from,toRecipients,ccRecipients,subject,receivedDateTime,bodyPreview,isRead,hasAttachments,webLink';

function call(input, method, path, opt) {
  opt = opt || {};
  // The text of a message is asked for as plain text, whatever it was written in.
  var req = { method: method, url: API + path, headers: { Authorization: 'Bearer ' + input.credential.accessToken, Prefer: 'outlook.body-content-type="text"' } };
  if (opt.query) req.query = opt.query;
  if (opt.body) req.body = opt.body;
  var r = http.request(req);
  if (r.status >= 400) throw new Error('Outlook answered ' + r.status + ': ' + ((r.body && r.body.error && r.body.error.message) || JSON.stringify(r.body).slice(0, 300)));
  return r.body && typeof r.body === 'object' ? r.body : {};
}
function address(r) { return ((r || {}).emailAddress || {}).address || ''; }
function addresses(list) { return (list || []).map(address).filter(Boolean).join(', '); }
// "a@x, b@y" as the list of people the service expects.
function people(s) {
  return String(s || '').split(/[,;]/).map(function (a) { return a.trim(); }).filter(Boolean).map(function (a) { return { emailAddress: { address: a } }; });
}
function shape(m, withText) {
  var o = {
    id: m.id, conversation: m.conversationId || '', from: address(m.from), fromName: ((m.from || {}).emailAddress || {}).name || '',
    to: addresses(m.toRecipients), cc: addresses(m.ccRecipients), subject: m.subject || '', date: m.receivedDateTime || '',
    snippet: m.bodyPreview || '', read: !!m.isRead, attachments: !!m.hasAttachments, url: m.webLink || ''
  };
  if (withText) o.text = (m.body || {}).content || '';
  return o;
}

function execute(input) {
  var p = input.params, id = encodeURIComponent(String(p.id || '').trim());
  if (input.step === 'send') {
    var msg = { subject: String(p.subject || ''), body: { contentType: p.html ? 'HTML' : 'Text', content: String(p.text || '') }, toRecipients: people(p.to) };
    if (!msg.toRecipients.length) throw new Error('give at least one address in To');
    if (people(p.cc).length) msg.ccRecipients = people(p.cc);
    if (people(p.bcc).length) msg.bccRecipients = people(p.bcc);
    if (people(p.replyTo).length) msg.replyTo = people(p.replyTo);
    call(input, 'POST', '/sendMail', { body: { message: msg } });
    return { sent: true, to: addresses(msg.toRecipients), subject: msg.subject };
  }
  if (input.step === 'search') {
    var limit = Math.max(1, Math.min(Number(p.limit) || 10, 100));
    var path = (p.folder && p.folder !== 'all' ? '/mailFolders/' + encodeURIComponent(p.folder) : '') + '/messages';
    var q = { $select: FIELDS + (p.body ? ',body' : ''), $top: String(limit) };
    var words = String(p.query || '').trim();
    if (words) {
      // A search cannot be combined with a filter or an order: it comes
      // newest first, and the unread ones are picked here.
      q.$search = '"' + words.replace(/\\/g, '\\\\').replace(/"/g, '\\"') + '"';
      if (p.unread) q.$top = '100';
    } else {
      q.$orderby = 'receivedDateTime desc';
      // A filter used with an order must start with the field of the order.
      if (p.unread) q.$filter = 'receivedDateTime ge 1900-01-01T00:00:00Z and isRead eq false';
    }
    var found = call(input, 'GET', path, { query: q }).value || [];
    if (p.unread) found = found.filter(function (m) { return !m.isRead; });
    return found.slice(0, limit).map(function (m) { return shape(m, !!p.body); });
  }
  if (input.step === 'get') {
    return shape(call(input, 'GET', '/messages/' + id, { query: { $select: FIELDS + ',body' } }), true);
  }
  if (input.step === 'reply') {
    call(input, 'POST', '/messages/' + id + (p.all ? '/replyAll' : '/reply'), { body: { comment: String(p.text || '') } });
    return { id: String(p.id), replied: true };
  }
  if (input.step === 'markRead') {
    var done = call(input, 'PATCH', '/messages/' + id, { body: { isRead: true } });
    return { id: done.id || String(p.id), read: true };
  }
  // trash
  var moved = call(input, 'POST', '/messages/' + id + '/move', { body: { destinationId: 'deleteditems' } });
  return { id: moved.id || String(p.id) };
}
