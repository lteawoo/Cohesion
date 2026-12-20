// Fenwick tree of corrections to the estimated row stride. Never scan the
// preceding rows when the scrollbar jumps to a distant part of a folder.
export class ExplorerRows {
  readonly count: number;
  private readonly corrections: Float64Array;

  readonly length: number;
  readonly columns: number;
  readonly stride: number;
  readonly gap: number;

  constructor(length: number, columns: number, stride: number, gap: number) {
    this.length = length;
    this.columns = columns;
    this.stride = stride;
    this.gap = gap;
    this.count = Math.ceil(length / columns);
    this.corrections = new Float64Array(this.count + 1);
  }

  top(row: number) {
    let height = row * this.stride;
    for (let i = row; i > 0; i -= i & -i) height += this.corrections[i];
    return height;
  }

  measure(row: number, height: number) {
    const delta = height + this.gap - (this.top(row + 1) - this.top(row));
    if (!delta) return;
    for (let i = row + 1; i <= this.count; i += i & -i) this.corrections[i] += delta;
  }

  rowAt(y: number) {
    let low = 0;
    let high = this.count;
    while (low + 1 < high) {
      const mid = (low + high) >>> 1;
      if (this.top(mid) <= y) low = mid;
      else high = mid;
    }
    return low;
  }

  range(y: number, height: number) {
    const first = Math.max(0, this.rowAt(y) - 2);
    const end = Math.min(this.count, this.rowAt(y + height) + 3);
    return {
      start: first * this.columns,
      end: Math.min(this.length, end * this.columns),
      paddingTop: this.top(first),
      paddingBottom: this.top(this.count) - this.top(end),
    };
  }

  intersect(rect: { left: number; right: number; top: number; bottom: number }, width: number) {
    const step = (width + this.gap) / this.columns;
    const result: number[] = [];
    const last = this.rowAt(rect.bottom);
    for (let row = this.rowAt(rect.top); row <= last; row++) {
      if (rect.bottom <= this.top(row) || rect.top >= this.top(row + 1) - this.gap) continue;
      for (let col = 0; col < this.columns; col++) {
        const index = row * this.columns + col;
        if (index < this.length && rect.left < (col + 1) * step - this.gap && rect.right > col * step) {
          result.push(index);
        }
      }
    }
    return result;
  }
}
