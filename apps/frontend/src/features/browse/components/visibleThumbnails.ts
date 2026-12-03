import { apiFetch } from '@/api/client';

type Tile = {
  spaceId: number;
  path: string;
  update: (version?: string) => void;
  visible: boolean;
};

// One observer and one readiness queue per grid, including multi-space search results.
export class VisibleThumbnails {
  private tiles = new Map<Element, Tile>();
  private dirty = new Set<Tile>();
  private observer?: IntersectionObserver;
  private request?: AbortController;

  watch(node: Element, spaceId: number, path: string, update: Tile['update']) {
    const tile: Tile = { spaceId, path, update, visible: false };
    if (!this.tiles.size) {
      window.addEventListener('cohesion:previews-changed', this.onChange);
      if (typeof IntersectionObserver !== 'undefined') {
        this.observer = new IntersectionObserver(entries => {
          for (const entry of entries) {
            const current = this.tiles.get(entry.target);
            if (!current || current.visible === entry.isIntersecting) continue;
            this.setVisible(current, entry.isIntersecting);
          }
        });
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
        this.request?.abort();
      }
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
    if (this.scheduled || this.request || !this.dirty.size) return;
    this.scheduled = true;
    queueMicrotask(() => {
      this.scheduled = false;
      void this.flush();
    });
  }

  private async flush() {
    const first = this.dirty.values().next().value;
    if (!first || this.request) return;
    const batch: Tile[] = [];
    for (const tile of this.dirty) {
      if (tile.spaceId !== first.spaceId) continue;
      batch.push(tile);
      this.dirty.delete(tile);
      if (batch.length === 128) break;
    }

    const controller = new AbortController();
    this.request = controller;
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
      this.request = undefined;
      this.schedule();
    }
  }
}
