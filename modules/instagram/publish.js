// Publishing takes two requests: the picture becomes a container, then the container is published.
var API = 'https://graph.facebook.com/v27.0/';

function call(input, method, path, extra) {
  var req = { method: method, url: API + path, headers: { Authorization: 'Bearer ' + input.credential.token } };
  if (method === 'GET') req.query = extra; else req.body = extra;
  var r = http.request(req);
  if (r.status >= 400 || (r.body && r.body.error)) {
    var e = (r.body && r.body.error) || {};
    throw new Error('Instagram answered ' + r.status + ': ' + (e.error_user_msg || e.message || JSON.stringify(r.body).slice(0, 300)));
  }
  return r.body || {};
}

function execute(input) {
  var p = input.params, account = encodeURIComponent(String(input.credential.accountId).trim());
  var container = { image_url: p.image };
  if (p.caption) container.caption = p.caption;
  var made = call(input, 'POST', account + '/media', container);
  var done = call(input, 'POST', account + '/media_publish', { creation_id: made.id });
  var post = done.id ? call(input, 'GET', encodeURIComponent(done.id), { fields: 'permalink,timestamp' }) : {};
  return { id: done.id, url: post.permalink || '', publishedAt: String(post.timestamp || '').replace(/\+0000$/, 'Z') };
}
