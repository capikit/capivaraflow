// One script for every step of the module (input.step says which).
var API = 'https://api.typeform.com/';

function call(input, path, query) {
  var req = { method: 'GET', url: API + path, headers: { Authorization: 'Bearer ' + input.credential.token } };
  if (query) req.query = query;
  var r = http.request(req);
  if (r.status >= 400) throw new Error('Typeform answered ' + r.status + ': ' + ((r.body && (r.body.description || r.body.code)) || JSON.stringify(r.body).slice(0, 300)));
  return r.body || {};
}
// The id of a form out of its address (.../to/abc123 or .../form/abc123/...), or as given.
function formId(v) {
  var s = String(v || '').trim();
  var m = s.match(/\/(?:to|form)\/([A-Za-z0-9_-]+)/);
  if (m) return m[1];
  if (!/^[A-Za-z0-9_-]+$/.test(s)) throw new Error('Say which form: its id or address.');
  return s;
}
// The title of every question by its id, groups included.
function titles(fields, into) {
  (fields || []).forEach(function (f) {
    into[f.id] = f.title || f.ref || f.id;
    if (f.properties && f.properties.fields) titles(f.properties.fields, into);
  });
  return into;
}
// An answer as a plain value.
function plain(a) {
  switch (a.type) {
    case 'choice': return a.choice ? (a.choice.label || a.choice.other || '') : '';
    case 'choices': return a.choices ? (a.choices.labels || []).concat(a.choices.other ? [a.choices.other] : []) : [];
    case 'payment': return a.payment ? a.payment.amount : '';
  }
  var v = a[a.type];
  return v === undefined ? '' : v;
}

function execute(input) {
  var p = input.params;
  if (input.step === 'listForms') {
    var want = Math.max(1, Math.min(Number(p.limit) || 50, 1000)), out = [];
    for (var page = 1; out.length < want; page++) {
      var q = { page: String(page), page_size: String(Math.min(200, Math.max(10, want - out.length))) };
      if (p.search) q.search = p.search;
      var res = call(input, 'forms', q);
      (res.items || []).forEach(function (f) {
        out.push({ id: f.id || '', title: f.title || '', url: ((f._links || {}).display) || '', createdAt: f.created_at || '', updatedAt: f.last_updated_at || '' });
      });
      if (!(res.items || []).length || page >= (Number(res.page_count) || 1)) break;
    }
    return out.slice(0, want);
  }
  // listResponses
  var id = formId(p.form);
  var names = titles(call(input, 'forms/' + id).fields, {});
  var query = { page_size: String(Math.max(1, Math.min(Number(p.limit) || 100, 1000))) };
  if (p.since) query.since = String(p.since);
  if (p.until) query.until = String(p.until);
  if (p.partial) query.response_type = 'completed,partial';
  return (call(input, 'forms/' + id + '/responses', query).items || []).map(function (r) {
    var answers = {};
    (r.answers || []).forEach(function (a) {
      var f = a.field || {};
      answers[names[f.id] || f.ref || f.id] = plain(a);
    });
    return { id: r.response_id || r.token || '', submittedAt: r.submitted_at || '', startedAt: r.landed_at || '', answers: answers, hidden: r.hidden || {} };
  });
}
