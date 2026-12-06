/** The most ids one mark-read call takes, as the API allows. */
export const maxBatch = 100;

/** The updates scrolled past and not yet sent: take gives the next batch, in the order they were passed. */
export class Batch {
  private ids: string[] = [];
  add(id: string) {
    if (!this.ids.includes(id)) this.ids.push(id);
  }
  take(): string[] {
    return this.ids.splice(0, maxBatch);
  }
  get size() {
    return this.ids.length;
  }
}

export const markedText = (n: number) => (n === 1 ? "1 update marked read." : `${n} updates marked read.`);
