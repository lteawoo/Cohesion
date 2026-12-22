import { apiFetch } from '@/api/client';

type Tile = {
  spaceId: number;
  path: string;
  update: (version?: string) => void;
  visible: boolean;
  ratio: number;
};

// One observer and one readiness queue per grid, including multi-space search results.
export class VisibleThumbnails {
  private tiles = new Map<Element, Tile>();
  private dirty = new Set<Tile>();
  private observer?: IntersectionObserver;
  private request?: { controller: AbortController; batch: Tile[] };

  watch(node: Element, spaceId: number, path: string, update: Tile['update']) {
    const tile: Tile = { spaceId, path, update, visible: false, ratio: 1 };
    if (!this.tiles.size) {
      window.addEventListener('cohesion:previews-changed', this.onChange);
      if (typeof IntersectionObserver !== 'undefined') {
        this.observer = new IntersectionObserver(entries => {
          for (const entry of entries) {
            const current = this.tiles.get(entry.target);
            if (!current) continue;
            current.ratio = entry.intersectionRatio ?? 1;
            if (current.visible === entry.isIntersecting) continue;
            this.setVisible(current, entry.isIntersecting);
          }
        }, { threshold: [0, 0.25, 0.5, 0.75, 1] });
      }
    }
    this.tiles.set(node, tile);
    if (this.observer) this.observer.observe(node);
    else this.setVisible(tile, true);

    return () => {
      this.observer?.unobserve(node);
      tile.visible = false;
      this.tiles.delete(node);
      this.dirty.delete(tile);
      if (this.tiles.size === 0) {
        this.observer?.disconnect();
        window.removeEventListener('cohesion:previews-changed', this.onChange);
      }
      this.schedule();
    };
  }

  private setVisible(tile: Tile, visible: boolean) {
    tile.visible = visible;
    if (visible) this.dirty.add(tile);
    else {
      this.dirty.delete(tile);
      tile.update();
    }
    this.schedule();
  }

  private onChange = (event: Event) => {
    const spaceId = (event as CustomEvent<number>).detail;
    for (const tile of this.tiles.values()) {
      if (tile.visible && tile.spaceId === spaceId) this.dirty.add(tile);
    }
    this.schedule();
  };

  private scheduled = false;
  private schedule() {
    // A slow response for an old viewport must not block the next one.
    if (this.request && !this.request.batch.some(tile => tile.visible)) {
      this.request.controller.abort();
      this.request = undefined;
    }
    if (this.scheduled || this.request || !this.dirty.size) return;
    this.scheduled = true;
    queueMicrotask(() => {
      this.scheduled = false;
      void this.flush();
    });
  }

  private async flush() {
    if (!this.dirty.size || this.request) return;
    const queued = [...this.dirty].sort((a, b) => b.ratio - a.ratio);
    const first = queued[0];
    const batch: Tile[] = [];
    for (const tile of queued) {
      if (tile.spaceId !== first.spaceId) continue;
      batch.push(tile);
      this.dirty.delete(tile);
      if (batch.length === 128) break;
    }

    const controller = new AbortController();
    this.request = { controller, batch };
    let ready: Record<string, string> = {};
    try {
      const result = await apiFetch(`/api/spaces/${first.spaceId}/preview-status`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ paths: [...new Set(batch.map(tile => tile.path))] }),
        signal: controller.signal,
        cache: 'no-store',
      });
      if (result.ok) ready = (await result.json()).ready;
    } catch {
      // Keep the file icon until visibility or worker activity changes.
    } finally {
      if (!controller.signal.aborted) {
        for (const tile of batch) {
          if (tile.visible && !this.dirty.has(tile)) {
            tile.update(ready && Object.hasOwn(ready, tile.path) ? ready[tile.path] : undefined);
          }
        }
      }
      if (this.request?.controller === controller) {
        this.request = undefined;
        this.schedule();
      }
    }
  }
}
