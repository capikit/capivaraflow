// Builds the message (headers, then the text in base64 so any language
// survives) and hands it to Gmail.
function word(s) {
  // Non-ASCII header text goes as an encoded word.
  return /^[\x20-\x7e]*$/.test(s) ? s : '=?UTF-8?B?' + $h.base64(s) + '?=';
}
function clean(s) { return String(s || '').replace(/[\r\n]+/g, ' ').trim(); }
function execute(input) {
  var p = input.params;
  var lines = ['To: ' + clean(p.to)];
  if (clean(p.cc)) lines.push('Cc: ' + clean(p.cc));
  if (clean(p.bcc)) lines.push('Bcc: ' + clean(p.bcc));
  if (clean(p.replyTo)) lines.push('Reply-To: ' + clean(p.replyTo));
  lines.push('Subject: ' + word(clean(p.subject)));
  lines.push('MIME-Version: 1.0');
  lines.push('Content-Type: text/' + (p.html ? 'html' : 'plain') + '; charset=UTF-8');
  lines.push('Content-Transfer-Encoding: base64');
  var body = $h.base64(String(p.text || '')).replace(/(.{76})/g, '$1\r\n');
  var raw = $h.base64url(lines.join('\r\n') + '\r\n\r\n' + body);
  var msg = { raw: raw };
  if (p.thread) msg.threadId = String(p.thread);
  var r = http.request({ method: 'POST', url: 'https://gmail.googleapis.com/gmail/v1/users/me/messages/send',
    headers: { Authorization: 'Bearer ' + input.credential.accessToken }, body: msg });
  if (r.status >= 400) throw new Error('Gmail answered ' + r.status + ': ' + JSON.stringify(r.body).slice(0, 300));
  return { id: r.body.id, thread: r.body.threadId };
}
