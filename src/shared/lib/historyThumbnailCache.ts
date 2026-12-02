import { schedulePreview } from "./previewQueue";

interface ThumbnailRead {
  result: Promise<string | null>;
  release(): void;
}

interface PendingThumbnail {
  controller: AbortController;
  started: boolean;
  readers: number;
  result: Promise<string | null>;
}

/** The caller keys each thumbnail by its committed history row and clears it when list access expires. */
export function createHistoryThumbnailCache(maxEntries: number, maxCharacters: number) {
  const ready = new Map<object, string>();
  const pending = new Map<object, PendingThumbnail>();
  let characters = 0;

  function remember(key: object, source: string) {
    if (source.length > maxCharacters || maxEntries < 1) return;
    while (ready.size >= maxEntries || characters + source.length > maxCharacters) {
      const oldest = ready.entries().next().value;
      if (!oldest) break;
      ready.delete(oldest[0]);
      characters -= oldest[1].length;
    }
    ready.set(key, source);
    characters += source.length;
  }

  function read(key: object, fetchThumbnail: () => Promise<string | null>): ThumbnailRead {
    const cached = ready.get(key);
    if (cached) {
      ready.delete(key);
      ready.set(key, cached);
      return { result: Promise.resolve(cached), release() {} };
    }
    let request = pending.get(key);
    if (!request) {
      const controller = new AbortController();
      const flight: PendingThumbnail = {
        controller, started: false, readers: 0,
        result: schedulePreview(controller.signal, () => {
          flight.started = true;
          return fetchThumbnail();
        }).then(source => {
          controller.signal.throwIfAborted();
          if (source) remember(key, source);
          return source;
        }).finally(() => {
          if (pending.get(key) === flight) pending.delete(key);
        }),
      };
      request = flight;
      pending.set(key, flight);
    }
    const joined = request;
    joined.readers++;
    let released = false;
    return {
      result: joined.result,
      release() {
        if (released) return;
        released = true;
        joined.readers--;
        // A running Host read cannot be unsent. A remounted row can join it;
        // a queued read with no remaining row is removed before it runs.
        if (joined.readers === 0 && !joined.started && pending.get(key) === joined) {
          pending.delete(key);
          joined.controller.abort();
        }
      },
    };
  }

  return {
    peek: (key: object) => ready.get(key),
    read,
    clear() {
      for (const { controller } of pending.values()) controller.abort();
      pending.clear();
      ready.clear();
      characters = 0;
    },
  };
}
