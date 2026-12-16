// One script for every step of the module (input.step says which).
var API = 'https://api.x.com/2/';
var FIELDS = { 'post.fields': 'created_at,author_id,public_metrics,lang', expansions: 'author_id', 'user.fields': 'username,name' };

function call(input, method, path, extra) {
  var req = { method: method, url: API + path, headers: { Authorization: 'Bearer ' + input.credential.accessToken } };
  if (method === 'GET') req.query = extra; else if (extra) req.body = extra;
  var r = http.request(req);
  if (r.status >= 400) {
    var b = r.body || {};
    throw new Error('X answered ' + r.status + ': ' + (b.detail || b.title || JSON.stringify(b).slice(0, 300)));
  }
  return r.body || {};
}
// A post's id out of its address, or as given.
function postId(v) {
  var s = String(v || '').trim();
  var m = s.match(/\/status\/(\d+)/);
  return m ? m[1] : s;
}
// The posts of an answer as plain items, with the user name of who wrote each.
function posts(res) {
  var users = {};
  ((res.includes || {}).users || []).forEach(function (u) { users[u.id] = u; });
  return (res.data || []).map(function (t) {
    var u = users[t.author_id] || {}, n = t.public_metrics || {};
    return {
      id: t.id, text: t.text, author: u.username || '', authorName: u.name || '', writtenAt: t.created_at || '', language: t.lang || '',
      likes: Number(n.like_count || 0), reposts: Number(n.retweet_count || 0), replies: Number(n.reply_count || 0), quotes: Number(n.quote_count || 0),
      url: 'https://x.com/' + (u.username || 'i') + '/status/' + t.id
    };
  });
}
function with_(q) {
  Object.keys(FIELDS).forEach(function (k) { q[k] = FIELDS[k]; });
  return q;
}

function execute(input) {
  var p = input.params;
  if (input.step === 'publish') {
    var body = { text: String(p.text || '') };
    if (p.replyTo) body.reply = { in_reply_to_tweet_id: postId(p.replyTo) };
    var made = call(input, 'POST', 'tweets', body).data || {};
    return { id: made.id, text: made.text, url: made.id ? 'https://x.com/i/status/' + made.id : '' };
  }
  if (input.step === 'search') {
    // The service takes 10 to 100 a page; fewer are cut here.
    var want = Math.max(1, Math.min(Number(p.limit) || 10, 100));
    var q = with_({ query: p.query, max_results: String(Math.max(10, want)) });
    if (p.order === 'relevancy') q.sort_order = 'relevancy';
    return posts(call(input, 'GET', 'tweets/search/recent', q)).slice(0, want);
  }
  if (input.step === 'userPosts') {
    var name = String(p.user || '').trim().replace(/^.*x\.com\//, '').replace(/^@/, '').replace(/[\/?#].*$/, '');
    var user = name ? (call(input, 'GET', 'users/by/username/' + encodeURIComponent(name), {}).data || {}) : (call(input, 'GET', 'users/me', {}).data || {});
    if (!user.id) throw new Error('no account was found for ' + (name || 'this connection'));
    var n = Math.max(1, Math.min(Number(p.limit) || 10, 100));
    var uq = with_({ max_results: String(Math.max(5, n)) });
    var skip = [p.replies ? '' : 'replies', p.reposts ? '' : 'retweets'].filter(Boolean).join(',');
    if (skip) uq.exclude = skip;
    return posts(call(input, 'GET', 'users/' + encodeURIComponent(user.id) + '/tweets', uq)).slice(0, n);
  }
  // deletePost
  var id = postId(p.post);
  var gone = call(input, 'DELETE', 'tweets/' + encodeURIComponent(id)).data || {};
  return { id: id, deleted: !!gone.deleted };
}
