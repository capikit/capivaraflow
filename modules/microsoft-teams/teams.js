// One script for every step of the module (input.step says which).
var API = 'https://graph.microsoft.com/v1.0';

function call(input, method, url, opt) {
  opt = opt || {};
  var req = { method: method, url: url.indexOf('https://') === 0 ? url : API + url, headers: { Authorization: 'Bearer ' + input.credential.accessToken } };
  if (opt.query) req.query = opt.query;
  if (opt.body) req.body = opt.body;
  var r = http.request(req);
  if (r.status >= 400) throw new Error('Teams answered ' + r.status + ': ' + ((r.body && r.body.error && r.body.error.message) || JSON.stringify(r.body).slice(0, 300)));
  return r.body && typeof r.body === 'object' ? r.body : {};
}
// A channel link carries both ids: .../l/channel/<channel>/<name>?groupId=<team>&...
function teamOf(v) {
  var m = String(v || '').match(/[?&]groupId=([0-9a-fA-F-]{36})/);
  return m ? m[1] : String(v || '').trim();
}
function channelOf(v) {
  var m = String(v || '').match(/\/l\/channel\/([^\/?]+)/);
  if (!m) return String(v || '').trim();
  try { return decodeURIComponent(m[1]); } catch (e) { return m[1]; }
}
function channelPath(p) {
  var team = teamOf(p.team || p.channel), channel = channelOf(p.channel);
  if (!team || /^https:/i.test(team)) throw new Error('say which team: its id, or give the channel as a link');
  return '/teams/' + encodeURIComponent(team) + '/channels/' + encodeURIComponent(channel);
}
function plain(html) {
  return String(html || '').replace(/<br\s*\/?>|<\/(p|div|li|tr|h\d)>/gi, '\n').replace(/<[^>]*>/g, '')
    .replace(/&nbsp;/g, ' ').replace(/&lt;/g, '<').replace(/&gt;/g, '>').replace(/&quot;/g, '"').replace(/&#39;/g, "'").replace(/&amp;/g, '&')
    .replace(/[ \t]+\n/g, '\n').replace(/\n{3,}/g, '\n\n').trim();
}
function shape(m) {
  var who = (m.from || {}).user || (m.from || {}).application || {};
  var body = m.body || {}, isHtml = String(body.contentType).toLowerCase() === 'html';
  return {
    id: m.id, from: who.displayName || '', fromId: who.id || '', subject: m.subject || '',
    text: isHtml ? plain(body.content) : String(body.content || ''), html: isHtml ? String(body.content || '') : '',
    createdAt: m.createdDateTime || '', changedAt: m.lastModifiedDateTime || '', replyTo: m.replyToId || '', url: m.webUrl || ''
  };
}

function execute(input) {
  var p = input.params;
  if (input.step === 'listTeams') {
    return (call(input, 'GET', '/me/joinedTeams').value || []).map(function (t) {
      return { id: t.id, name: t.displayName, description: t.description || '' };
    });
  }
  if (input.step === 'listChannels') {
    var list = call(input, 'GET', '/teams/' + encodeURIComponent(teamOf(p.team)) + '/channels', { query: { $select: 'id,displayName,description,webUrl,membershipType' } });
    return (list.value || []).map(function (c) {
      return { id: c.id, name: c.displayName, description: c.description || '', url: c.webUrl || '', kind: c.membershipType || '' };
    });
  }
  var thread = String(p.replyTo || '').trim();
  var path = channelPath(p) + '/messages' + (thread ? '/' + encodeURIComponent(thread) + '/replies' : '');
  if (input.step === 'sendMessage') {
    var msg = { body: { contentType: p.html ? 'html' : 'text', content: String(p.text || '') } };
    if (p.subject && !thread) msg.subject = String(p.subject);
    var made = call(input, 'POST', path, { body: msg });
    return { id: made.id, url: made.webUrl, createdAt: made.createdDateTime };
  }
  // readMessages: pages of 50 at most, until there are enough.
  var want = Math.max(1, Math.min(Number(p.limit) || 20, 500)), out = [], q = { $top: String(Math.min(want, 50)) };
  for (var pages = 0; path && out.length < want && pages < 20; pages++) {
    var page = call(input, 'GET', path, q ? { query: q } : {});
    (page.value || []).forEach(function (m) {
      if (out.length < want && (m.messageType || 'message') === 'message' && !m.deletedDateTime) out.push(shape(m));
    });
    path = page['@odata.nextLink'];
    q = null; // the address of the next page already carries it
  }
  return out;
}
