import { readdirSync, readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';
import { decodeServerMessage, encodeClientMessage, ProtocolError, type ClientMessage } from '../src/index.js';

const examples = new URL('../../../../protocol/examples/', import.meta.url);
const load = (kind: string) =>
  readdirSync(new URL(`${kind}/`, examples)).map(
    (name) => [name, readFileSync(new URL(`${kind}/${name}`, examples), 'utf8')] as const,
  );

describe('shared example messages', () => {
  it('finds the examples', () => {
    expect(load('server').length).toBeGreaterThan(3);
    expect(load('client').length).toBeGreaterThan(2);
  });
  it.each(load('server'))('reads server/%s', (_, text) => {
    expect(decodeServerMessage(text)).toEqual(JSON.parse(text));
  });
  it.each(load('client'))('writes client/%s', (_, text) => {
    const message = JSON.parse(text) as ClientMessage;
    expect(JSON.parse(encodeClientMessage(message))).toEqual(message);
  });
});

describe('decodeServerMessage', () => {
  it('ignores message types it does not know', () => {
    expect(decodeServerMessage('{"v":1,"type":"later","id":"s1"}')).toBeNull();
  });
  it.each([
    'nope',
    '[]',
    '{"v":2,"type":"end","id":"s1","reason":"completed"}',
    '{"v":1,"type":"lines","id":"s1","lines":[{"text":1}]}',
    '{"v":1,"type":"gap","id":"s1","skipped":-1}',
    '{"v":1,"type":"end","reason":"completed"}',
  ])('refuses %s', (text) => {
    expect(() => decodeServerMessage(text)).toThrow(ProtocolError);
  });
});
