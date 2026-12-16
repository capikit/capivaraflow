// One script for every step of the module (input.step says which).
// Keys of free accounts end in ":fx" and only work on the free address.
function base(key) {
  return /:fx$/.test(String(key || '').trim()) ? 'https://api-free.deepl.com' : 'https://api.deepl.com';
}

function call(input, method, path, body, query) {
  var key = String(input.credential.key || '').trim();
  var req = { method: method, url: base(key) + path, headers: { Authorization: 'DeepL-Auth-Key ' + key, Accept: 'application/json' } };
  if (body) req.body = body;
  if (query) req.query = query;
  var r = http.request(req);
  var b = r.body && typeof r.body === 'object' ? r.body : {};
  if (r.status === 456) throw new Error('DeepL answered 456: the characters of this period are used up');
  if (r.status >= 400) throw new Error('DeepL answered ' + r.status + ': ' + (b.message || JSON.stringify(r.body || '').slice(0, 300)));
  return r.body;
}

function execute(input) {
  var p = input.params;
  if (input.step === 'translate') {
    var text = String(p.text == null ? '' : p.text);
    if (!text.trim()) throw new Error('give a text to translate');
    var target = String(p.target || '').trim().toUpperCase();
    if (!target) throw new Error('give the language to translate into, such as PT-BR');
    var req = { text: [text], target_lang: target };
    var source = String(p.source || '').trim().toUpperCase();
    if (source) req.source_lang = source;
    if (p.formality) req.formality = p.formality;
    var out = (call(input, 'POST', '/v2/translate', req) || {}).translations || [];
    var t = out[0] || {};
    return { text: t.text || '', detectedSource: t.detected_source_language || '', target: target };
  }
  if (input.step === 'languages') {
    var into = p.kind !== 'source';
    var all = call(input, 'GET', '/v3/languages', null, { resource: 'translate_text' });
    return (Array.isArray(all) ? all : [])
      .filter(function (l) { return into ? l.usable_as_target : l.usable_as_source; })
      .map(function (l) {
        var f = l.features || {};
        return { code: l.lang || '', name: l.name || '', formality: into && !!f.formality, beta: l.status === 'beta' };
      });
  }
  // usage
  var u = call(input, 'GET', '/v2/usage') || {};
  var used = Number(u.character_count || 0), limit = Number(u.character_limit || 0);
  return { used: used, limit: limit, left: Math.max(0, limit - used), periodStart: u.start_time || '', periodEnd: u.end_time || '' };
}
