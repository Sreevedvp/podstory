/** Stream protocol version 1. The contract is in /protocol/README.md. */
export const PROTOCOL_VERSION = 1;

export interface Target {
  readonly namespace: string;
  readonly pod: string;
  /** Optional when the pod has only one container. */
  readonly container?: string;
}

export interface SubscribeMessage {
  readonly v: 1;
  readonly type: 'subscribe';
  readonly id: string;
  readonly target: Target;
  readonly tail?: number;
  readonly since?: string;
  readonly previous?: boolean;
}

export interface UnsubscribeMessage {
  readonly v: 1;
  readonly type: 'unsubscribe';
  readonly id: string;
}

export type ClientMessage = SubscribeMessage | UnsubscribeMessage;

export interface WireLine {
  /** RFC 3339 in UTC, or empty when the source gave no timestamp. */
  readonly ts: string;
  readonly text: string;
  readonly truncated?: boolean;
}

export type EndReason =
  | 'completed'
  | 'grant_expired'
  | 'grant_revoked'
  | 'session_ended'
  | 'access_check_failed'
  | 'source_error'
  // Servers may add reasons within version 1.
  | (string & {});

export type ErrorCode =
  | 'bad_request'
  | 'forbidden'
  | 'not_found'
  | 'too_many_streams'
  | 'unavailable'
  | (string & {});

export type ServerMessage =
  | { readonly v: 1; readonly type: 'lines'; readonly id: string; readonly lines: readonly WireLine[] }
  | { readonly v: 1; readonly type: 'gap'; readonly id: string; readonly skipped: number }
  | { readonly v: 1; readonly type: 'end'; readonly id: string; readonly reason: EndReason }
  | {
      readonly v: 1;
      readonly type: 'error';
      readonly id: string;
      readonly code: ErrorCode;
      readonly message: string;
    };

export class ProtocolError extends Error {
  override readonly name = 'ProtocolError';
}

export function encodeClientMessage(message: ClientMessage): string {
  return JSON.stringify(message);
}

/**
 * Reads one server frame. Returns null for a message type this client does not
 * know, which the protocol says to ignore, and throws for a broken frame.
 */
export function decodeServerMessage(data: string): ServerMessage | null {
  let value: unknown;
  try {
    value = JSON.parse(data);
  } catch {
    throw new ProtocolError('The frame is not JSON.');
  }
  if (!isRecord(value)) throw new ProtocolError('The frame is not an object.');
  if (value['v'] !== PROTOCOL_VERSION) {
    throw new ProtocolError(`Unsupported protocol version ${String(value['v'])}.`);
  }
  const { type, id } = value;
  if (typeof type !== 'string') throw new ProtocolError('The message has no type.');
  if (typeof id !== 'string') throw new ProtocolError('The message has no id.');

  switch (type) {
    case 'lines': {
      const lines = value['lines'];
      if (!Array.isArray(lines) || !lines.every(isWireLine)) {
        throw new ProtocolError('The lines message is malformed.');
      }
      return { v: 1, type, id, lines };
    }
    case 'gap': {
      const skipped = value['skipped'];
      if (typeof skipped !== 'number' || !Number.isInteger(skipped) || skipped < 0) {
        throw new ProtocolError('The gap message is malformed.');
      }
      return { v: 1, type, id, skipped };
    }
    case 'end': {
      const reason = value['reason'];
      if (typeof reason !== 'string') throw new ProtocolError('The end message is malformed.');
      return { v: 1, type, id, reason };
    }
    case 'error': {
      const { code, message } = value;
      if (typeof code !== 'string' || typeof message !== 'string') {
        throw new ProtocolError('The error message is malformed.');
      }
      return { v: 1, type, id, code, message };
    }
    default:
      return null;
  }
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value);
}

function isWireLine(value: unknown): value is WireLine {
  return isRecord(value) && typeof value['ts'] === 'string' && typeof value['text'] === 'string';
}
