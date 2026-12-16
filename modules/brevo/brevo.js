// One script for every step of the module (input.step says which).
var API = 'https://api.brevo.com/v3/';

function call(input, method, path, body, query) {
  var req = { method: method, url: API + path, headers: { 'api-key': input.credential.apiKey, Accept: 'application/json' } };
  if (body) req.body = body;
  if (query) req.query = query;
  var r = http.request(req);
  var b = r.body && typeof r.body === 'object' ? r.body : {};
  if (r.status >= 400) throw new Error('Brevo answered ' + r.status + ': ' + (b.message || JSON.stringify(r.body).slice(0, 300)));
  return b;
}
function addresses(v) {
  return (Array.isArray(v) ? v : String(v || '').split(/[,;\n]/)).map(function (x) { return String(x).trim(); }).filter(function (x) { return x; });
}
function object(v, name) {
  if (typeof v === 'string' && v.trim()) v = JSON.parse(v);
  if (v === '' || v === null || v === undefined) return {};
  if (typeof v !== 'object' || Array.isArray(v)) throw new Error(name + ' must be an object of name and value');
  return v;
}

function execute(input) {
  var p = input.params;
  if (input.step === 'sendEmail') {
    var to = addresses(p.to);
    if (!to.length) throw new Error('give at least one address to send to');
    var mail = { to: to.map(function (a) { return { email: a }; }) };
    if (p.fromEmail) mail.sender = p.fromName ? { email: p.fromEmail, name: p.fromName } : { email: p.fromEmail };
    if (p.replyTo) mail.replyTo = { email: p.replyTo };
    if (p.subject) mail.subject = p.subject;
    var values = object(p.values, 'the values of the template');
    if (Object.keys(values).length) mail.params = values;
    if (p.template) {
      var t = Number(p.template);
      if (!(t > 0)) throw new Error('the template must be its number, got ' + p.template);
      mail.templateId = t;
    } else {
      if (!p.fromEmail || !p.subject || !p.text) throw new Error('without a template, give the sender, the subject and the text');
      mail[p.html ? 'htmlContent' : 'textContent'] = String(p.text);
    }
    var sent = call(input, 'POST', 'smtp/email', mail);
    return { messageId: sent.messageId || (sent.messageIds || [])[0] || '', to: to };
  }
  if (input.step === 'upsertContact') {
    var attrs = {}, more = object(p.attributes, 'the other fields');
    Object.keys(more).forEach(function (k) { attrs[k] = more[k]; });
    if (p.firstName) attrs.FIRSTNAME = p.firstName;
    if (p.lastName) attrs.LASTNAME = p.lastName;
    var email = String(p.email).trim();
    var contact = { email: email, updateEnabled: true };
    if (Object.keys(attrs).length) contact.attributes = attrs;
    var lists = addresses(p.lists).map(Number).filter(function (n) { return n > 0; });
    if (lists.length) contact.listIds = lists;
    // A new contact answers with its id; a change answers with nothing.
    var saved = call(input, 'POST', 'contacts', contact);
    return { email: email, id: saved.id || null, created: !!saved.id };
  }
  if (input.step === 'getContact') {
    var c = call(input, 'GET', 'contacts/' + encodeURIComponent(String(p.email).trim()), null, { identifierType: 'email_id' });
    var a = c.attributes || {};
    return {
      id: c.id, email: c.email || '', firstName: a.FIRSTNAME || a.PRENOM || '', lastName: a.LASTNAME || a.NOM || '', attributes: a, lists: c.listIds || [],
      blocked: !!c.emailBlacklisted, createdAt: c.createdAt || null, changedAt: c.modifiedAt || null
    };
  }
  if (input.step === 'addToList') {
    var list = Number(String(p.list).replace('#', '').trim());
    if (!(list > 0)) throw new Error('the list must be its number, got ' + p.list);
    var emails = addresses(p.emails).slice(0, 150);
    if (!emails.length) throw new Error('give at least one address');
    var res = call(input, 'POST', 'contacts/lists/' + list + '/contacts/add', { emails: emails }).contacts || {};
    return { list: list, added: res.success || [], failed: res.failure || [] };
  }
  // listLists
  var all = call(input, 'GET', 'contacts/lists', null, { limit: Math.max(1, Math.min(Number(p.limit) || 50, 50)), offset: 0, sort: 'desc' }).lists || [];
  return all.map(function (l) { return { id: l.id, name: l.name, contacts: l.uniqueSubscribers || l.totalSubscribers || 0, folderId: l.folderId || null }; });
}
