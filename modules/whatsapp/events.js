// Turns one call of the WhatsApp Cloud API webhook into events: one per
// message received and one per status of a message sent. The body was
// already proved to come from Meta (X-Hub-Signature-256).
function execute(input) {
  var out = [];
  var body = input.body || {};
  var iso = function (ts) {
    var n = Number(ts);
    return n > 0 ? new Date(n * 1000).toISOString() : '';
  };
  (body.entry || []).forEach(function (entry) {
    (entry.changes || []).forEach(function (change) {
      var v = change.value || {};
      var phoneNumberId = String((v.metadata || {}).phone_number_id || '');
      var names = {};
      (v.contacts || []).forEach(function (c) {
        names[c.wa_id] = (c.profile || {}).name || '';
      });
      (v.messages || []).forEach(function (m) {
        var e = {
          kind: 'message', messageId: String(m.id || ''), from: String(m.from || ''), name: names[m.from] || '',
          timestamp: iso(m.timestamp), type: String(m.type || ''), text: '', phoneNumberId: phoneNumberId,
          replyTo: (m.context && m.context.id) || ''
        };
        var media = m[m.type];
        switch (m.type) {
          case 'text':
            e.text = (m.text || {}).body || '';
            break;
          case 'button':
            e.text = (m.button || {}).text || '';
            break;
          case 'interactive':
            var i = m.interactive || {};
            e.text = (i.button_reply || i.list_reply || {}).title || '';
            break;
          case 'reaction':
            e.text = (m.reaction || {}).emoji || '';
            e.replyTo = (m.reaction || {}).message_id || e.replyTo;
            break;
          case 'image':
          case 'audio':
          case 'video':
          case 'document':
          case 'sticker':
            e.mediaId = (media || {}).id || '';
            e.mimeType = (media || {}).mime_type || '';
            if ((media || {}).caption) e.caption = media.caption;
            if ((media || {}).filename) e.filename = media.filename;
            break;
        }
        out.push(e);
      });
      (v.statuses || []).forEach(function (s) {
        out.push({
          kind: 'status', messageId: String(s.id || ''), status: String(s.status || ''), recipientId: String(s.recipient_id || ''),
          timestamp: iso(s.timestamp), phoneNumberId: phoneNumberId, type: 'status'
        });
      });
    });
  });
  return out;
}
