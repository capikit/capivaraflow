// On a touch screen Enter starts a new line and the button sends: a phone's
// keyboard has no Shift+Enter.
const touch = typeof matchMedia !== 'undefined' && matchMedia('(pointer: coarse)').matches;

type Key = Pick<KeyboardEvent, 'key' | 'shiftKey' | 'isComposing'>;

/** Whether this key sends what was written in a box of many lines. */
export const sends = (e: Key, onTouch = touch) =>
	e.key === 'Enter' && !e.shiftKey && !e.isComposing && !onTouch;
