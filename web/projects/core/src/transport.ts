export interface ConnectionHandlers {
  onOpen(): void;
  onMessage(data: string): void;
  /** Called once, also when the connection could not be opened. */
  onClose(): void;
}

export interface Connection {
  send(data: string): void;
  close(): void;
}

/** Opens one connection. Tests and demos can replace the WebSocket with this. */
export type Transport = (handlers: ConnectionHandlers) => Connection;

/** Connects to a ws, wss, http, https or relative URL. */
export function webSocketTransport(url: string): Transport {
  return (handlers) => {
    const absolute = new URL(url, globalThis.location?.href);
    absolute.protocol = absolute.protocol.replace(/^http/, 'ws');
    const socket = new WebSocket(absolute);
    let closed = false;
    socket.onopen = () => !closed && handlers.onOpen();
    socket.onmessage = (event) => {
      if (!closed && typeof event.data === 'string') handlers.onMessage(event.data);
    };
    socket.onclose = () => {
      if (closed) return;
      closed = true;
      handlers.onClose();
    };
    return {
      send: (data) => socket.send(data),
      close: () => {
        closed = true;
        socket.close(1000);
      },
    };
  };
}
