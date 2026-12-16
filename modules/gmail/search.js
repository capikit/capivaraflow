function header(msg, name) {
  var hs = (msg.payload && msg.payload.headers) || [];
  for (var i = 0; i < hs.length; i++) if (hs[i].name.toLowerCase() === name) return hs[i].value;
  return "";
}
// The text of a message: its plain part, or the HTML one when there is no other.
function textOf(part, want) {
  if (!part) return "";
  if (part.mimeType === want && part.body && part.body.data) return $h.unbase64url(part.body.data);
  var ps = part.parts || [];
  for (var i = 0; i < ps.length; i++) { var t = textOf(ps[i], want); if (t) return t; }
  return "";
}
function shape(msg, withText) {
  var o = { id: msg.id, thread: msg.threadId, from: header(msg, "from"), to: header(msg, "to"), subject: header(msg, "subject"),
    date: msg.internalDate ? new Date(Number(msg.internalDate)).toISOString() : "", snippet: msg.snippet || "", labels: msg.labelIds || [] };
  if (withText) o.text = textOf(msg.payload, "text/plain") || textOf(msg.payload, "text/html");
  return o;
}
function call(input, req) {
  req.headers = { Authorization: "Bearer " + input.credential.accessToken };
  var r = http.request(req);
  if (r.status >= 400) throw new Error("Gmail answered " + r.status + ": " + JSON.stringify(r.body).slice(0, 300));
  return r.body;
}
var API = "https://gmail.googleapis.com/gmail/v1/users/me/";

function execute(input) {
  var p = input.params;
  var limit = Math.max(1, Math.min(Number(p.limit) || 10, 50));
  var list = call(input, { method: 'GET', url: API + 'messages', query: { q: p.query || '', maxResults: String(limit) } });
  return (list.messages || []).map(function (m) {
    var q = p.body ? { format: 'full' } : { format: 'metadata' };
    return shape(call(input, { method: 'GET', url: API + 'messages/' + m.id, query: q }), !!p.body);
  });
}
