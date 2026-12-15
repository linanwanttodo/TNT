import { Chat } from "./Chat";

/**
 * Cursor has a single chat column and no permanent session sidebar; the
 * history lives on its own route. Continue's wide-screen `<aside>` with the
 * session list used to squeeze the chat (and broke the composer) on wide
 * panels, so it is gone.
 */
export default function GUI() {
  return (
    <div className="flex h-full min-h-0 w-full flex-col overflow-x-hidden">
      <Chat />
    </div>
  );
}
