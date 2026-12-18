import { getContext, setContext } from 'svelte';
import type { Chat } from './chat.svelte';

// The conversation an assistant panel shows, for the cards and meters in it.
const KEY = Symbol('chat');
export const setChat = (c: Chat) => setContext(KEY, c);
export const getChat = () => getContext<Chat | undefined>(KEY);
