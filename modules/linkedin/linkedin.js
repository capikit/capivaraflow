// One script for every step of the module (input.step says which).
// The versioned API wants its month in every request; LinkedIn retires a version about a year after it comes out.
var VERSION = '202611';

function call(input, method, url, body) {
  var req = { method: method, url: url, headers: { Authorization: 'Bearer ' + input.credential.accessToken } };
  if (url.indexOf('/rest/') >= 0) {
    req.headers['LinkedIn-Version'] = VERSION;
    req.headers['X-Restli-Protocol-Version'] = '2.0.0';
  }
  if (method === 'DELETE') req.headers['X-RestLi-Method'] = 'DELETE';
  if (body) req.body = body;
  var r = http.request(req);
  if (r.status >= 400) {
    var b = r.body || {};
    throw new Error('LinkedIn answered ' + r.status + ': ' + (b.message || b.error_description || JSON.stringify(b).slice(0, 300)));
  }
  return r;
}
function me(input) { return call(input, 'GET', 'https://api.linkedin.com/v2/userinfo').body || {}; }
// A post id (urn:li:share:... or urn:li:ugcPost:...) out of a longer text, or as given.
function urnOf(v) {
  var s = decodeURIComponent(String(v || '').trim());
  var m = s.match(/urn:li:(?:share|ugcPost):\d+/);
  return m ? m[0] : s;
}

// The text of a post is read in LinkedIn's own markup: its marks are escaped so the text comes out as written.
// A # before a word stays, so hashtags work.
function plain(text) {
  return String(text || '').replace(/[\\|{}@\[\]()<>*_~]/g, '\\$&').replace(/#(?![A-Za-z0-9\u00C0-\uFFFF])/g, '\\#');
}

function execute(input) {
  var p = input.params;
  if (input.step === 'profile') {
    var u = me(input);
    return { id: u.sub, name: u.name, firstName: u.given_name, lastName: u.family_name, picture: u.picture || '', locale: typeof u.locale === 'object' && u.locale ? (u.locale.language || '') + (u.locale.country ? '-' + u.locale.country : '') : (u.locale || '') };
  }
  if (input.step === 'deletePost') {
    var urn = urnOf(p.post);
    call(input, 'DELETE', 'https://api.linkedin.com/rest/posts/' + encodeURIComponent(urn));
    return { id: urn, deleted: true };
  }
  // publishText and publishLink
  var person = me(input).sub;
  if (!person) throw new Error('LinkedIn did not say who the connected person is');
  var post = {
    author: 'urn:li:person:' + person, commentary: plain(p.text), visibility: p.audience === 'connections' ? 'CONNECTIONS' : 'PUBLIC',
    distribution: { feedDistribution: 'MAIN_FEED', targetEntities: [], thirdPartyDistributionChannels: [] },
    lifecycleState: 'PUBLISHED', isReshareDisabledByAuthor: false
  };
  if (input.step === 'publishLink') {
    var article = { source: p.link, title: p.title || p.link };
    if (p.description) article.description = p.description;
    post.content = { article: article };
  }
  var r = call(input, 'POST', 'https://api.linkedin.com/rest/posts', post);
  var id = r.headers['x-restli-id'] || (r.body && r.body.id) || '';
  return { id: id, url: id ? 'https://www.linkedin.com/feed/update/' + id + '/' : '' };
}
