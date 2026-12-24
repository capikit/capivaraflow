// Reads what people wrote to the bot. state.offset is the number of the next
// update to read, so no message is read twice.
function updates(input, offset, wait) {
  var query = { timeout: wait, allowed_updates: '["message"]' };
  if (offset) query.offset = offset;
  var res = http.request({
    method: 'GET',
    url: 'https://api.telegram.org/bot' + input.credential.token + '/getUpdates',
    query: query
  });
  var body = res.body || {};
  if (body.ok) return body.result || [];
  if (res.status === 409)
    throw new Error('Telegram refused: this bot already delivers its messages somewhere else (a webhook, or another program reading them). A bot\'s messages can be read from one place only');
  throw new Error(body.description ? 'Telegram refused: ' + body.description : 'Telegram answered ' + res.status);
}

// The fields a reply needs on top, the whole message under "message".
function eventOf(update) {
  var m = update.message;
  if (!m) return null;
  var chat = m.chat || {}, from = m.from || {};
  var id = function (v) { return typeof v === 'number' ? String(v) : ''; };
  return {
    chatId: id(chat.id), text: m.text || m.caption || '', messageId: id(m.message_id),
    fromId: id(from.id), fromName: [from.first_name, from.last_name].filter(Boolean).join(' '),
    username: from.username, chatType: chat.type, date: m.date, message: m
  };
}

function execute(input) {
  if (!input.credential.token) throw new Error('the Telegram connection has no token');
  var only = input.params.chatId || '';
  var wanted = function (u) {
    var e = eventOf(u);
    return e && (!only || e.chatId === only) ? e : null;
  };
  if (input.test) {
    var found = updates(input, 0, 0).map(wanted).filter(Boolean);
    if (!found.length)
      throw new Error('no message is waiting: write something to the bot and test again (an active workflow with this bot takes the messages as they arrive)');
    return [{ event: found[found.length - 1] }];
  }
  if (!input.state) {
    var last = updates(input, -1, 0);
    return [{ state: { offset: last.length ? last[last.length - 1].update_id + 1 : 1 } }];
  }
  return updates(input, input.state.offset, input.wait).map(function (u) {
    return { event: wanted(u), state: { offset: u.update_id + 1 } };
  });
}
