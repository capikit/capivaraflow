// One script for every step of the module (input.step says which).
// monday.com answers 200 with an "errors" list when a query fails: that is an error here.
function gql(input, query, variables) {
  var r = http.request({ method: 'POST', url: 'https://api.monday.com/v2',
    headers: { Authorization: input.credential.token, 'API-Version': '2026-10' }, body: { query: query, variables: variables || {} } });
  var b = r.body || {};
  if (b.errors && b.errors.length) throw new Error('monday.com refused: ' + b.errors.map(function (e) { return e.message; }).join('; '));
  if (b.error_message) throw new Error('monday.com refused: ' + b.error_message);
  if (r.status >= 400) throw new Error('monday.com answered ' + r.status + ': ' + JSON.stringify(b).slice(0, 300));
  return b.data || {};
}
// The id of a board out of its address (.../boards/123...), or as given.
function boardId(v) {
  var s = String(v || '').trim();
  var m = s.match(/\/boards\/(\d+)/);
  if (m) return m[1];
  if (!/^\d+$/.test(s)) throw new Error('Say which board: its address or id.');
  return s;
}
// The id of an item out of its address (.../pulses/456), or as given.
function itemId(v) {
  var s = String(v || '').trim();
  var m = s.match(/\/pulses\/(\d+)/);
  if (m) return m[1];
  if (!/^\d+$/.test(s)) throw new Error('Say which item: its address or id.');
  return s;
}
var ITEM = 'id name state url created_at updated_at group { title } column_values { id text }';
function shape(i) {
  var cols = {};
  (i.column_values || []).forEach(function (c) { cols[c.id] = c.text === null || c.text === undefined ? '' : c.text; });
  return { id: i.id || '', name: i.name || '', group: (i.group || {}).title || '', state: i.state || '', url: i.url || '',
    createdAt: i.created_at || '', updatedAt: i.updated_at || '', columns: cols };
}

function execute(input) {
  var p = input.params;
  if (input.step === 'listItems') {
    var want = Math.max(1, Math.min(Number(p.limit) || 100, 5000)), out = [];
    var first = gql(input, 'query($board: [ID!], $limit: Int!) { boards(ids: $board) { items_page(limit: $limit) { cursor items { ' + ITEM + ' } } } }',
      { board: [boardId(p.board)], limit: Math.min(100, want) });
    var page = ((first.boards || [])[0] || {}).items_page || {};
    for (;;) {
      (page.items || []).forEach(function (i) { out.push(shape(i)); });
      if (out.length >= want || !page.cursor || !(page.items || []).length) break;
      page = gql(input, 'query($cursor: String!, $limit: Int!) { next_items_page(cursor: $cursor, limit: $limit) { cursor items { ' + ITEM + ' } } }',
        { cursor: page.cursor, limit: Math.min(100, want - out.length) }).next_items_page || {};
    }
    return out.slice(0, want);
  }
  if (input.step === 'createItem') {
    var vars = { board: boardId(p.board), name: p.name };
    var values = p.values;
    if (typeof values === 'string' && values.trim()) values = JSON.parse(values);
    if (p.group) vars.group = p.group;
    if (values && typeof values === 'object' && Object.keys(values).length) vars.values = JSON.stringify(values);
    var made = gql(input, 'mutation($board: ID!, $name: String!, $group: String, $values: JSON) { create_item(board_id: $board, item_name: $name, group_id: $group, column_values: $values) { id name url } }', vars).create_item || {};
    return { id: made.id || '', name: made.name || '', url: made.url || '' };
  }
  var item = itemId(p.item);
  if (input.step === 'setColumn') {
    var value = p.value === null || p.value === undefined ? '' : String(p.value);
    var changed = gql(input, 'mutation($board: ID!, $item: ID!, $column: String!, $value: String) { change_simple_column_value(board_id: $board, item_id: $item, column_id: $column, value: $value) { id name } }',
      { board: boardId(p.board), item: item, column: p.column, value: value }).change_simple_column_value || {};
    return { id: changed.id || item, name: changed.name || '', column: p.column, value: value };
  }
  // addUpdate
  var u = gql(input, 'mutation($item: ID!, $body: String!) { create_update(item_id: $item, body: $body) { id created_at } }', { item: item, body: p.text }).create_update || {};
  return { id: u.id || '', item: item, createdAt: u.created_at || '' };
}
