/** A fixed-size list. Adding to a full buffer drops the oldest item. */
export class RingBuffer<T> {
  private readonly slots: (T | undefined)[];
  private head = 0;
  private count = 0;

  constructor(readonly capacity: number) {
    if (!Number.isInteger(capacity) || capacity < 1) {
      throw new RangeError('The capacity must be a positive integer.');
    }
    this.slots = new Array<T | undefined>(capacity);
  }

  get length(): number {
    return this.count;
  }

  /** Adds an item and returns the one it pushed out, if any. */
  push(item: T): T | undefined {
    const slot = (this.head + this.count) % this.capacity;
    if (this.count < this.capacity) {
      this.slots[slot] = item;
      this.count++;
      return undefined;
    }
    const evicted = this.slots[slot];
    this.slots[slot] = item;
    this.head = (this.head + 1) % this.capacity;
    return evicted;
  }

  /** Item at a position, where 0 is the oldest. */
  at(index: number): T | undefined {
    if (index < 0 || index >= this.count) return undefined;
    return this.slots[(this.head + index) % this.capacity];
  }

  slice(start: number, end: number): T[] {
    const from = Math.max(0, start);
    const to = Math.min(this.count, end);
    const result: T[] = [];
    for (let i = from; i < to; i++) result.push(this.at(i) as T);
    return result;
  }

  clear(): void {
    this.slots.fill(undefined);
    this.head = 0;
    this.count = 0;
  }

  *[Symbol.iterator](): IterableIterator<T> {
    for (let i = 0; i < this.count; i++) yield this.at(i) as T;
  }
}
