export type CaptureRect = { x: number; y: number; width: number; height: number };
export type RegionCaptureSession = CaptureRect & {
  token: string;
  scale: number;
  generation: number;
  presented: boolean;
  fit_image?: boolean;
};
export type RegionSessionChange = { token: string | null; generation: number };
type FrameBytes = ArrayBuffer | number[];

export interface RegionCapturePort<Frame> {
  readSession(): Promise<RegionCaptureSession>;
  readFrame(token: string): Promise<FrameBytes>;
  isVisible(): Promise<boolean>;
  canDecode(session: RegionCaptureSession): boolean;
  matchesLayout(session: RegionCaptureSession): boolean;
  decode(bytes: FrameBytes, session: RegionCaptureSession, current: () => boolean): Promise<Frame | null>;
  showFrame(frame: Frame, session: RegionCaptureSession, revision: number): void;
  releaseFrame(frame: Frame): void;
  resetFrame(): void;
  present(session: RegionCaptureSession): Promise<unknown>;
  park(token: string): Promise<unknown>;
  crop(token: string, rect: CaptureRect): Promise<unknown>;
  report(error: unknown): void;
}

export function createRegionCapture<Frame>(port: RegionCapturePort<Frame>) {
  let revision = 0;
  let visibility = 0;
  let generation = -1;
  let token: string | null = null;
  let lastSelection: string | null = null;
  let parking: string | null = null;
  let pending: RegionCaptureSession | null = null;
  let ready: RegionCaptureSession | null = null;
  let submitting: RegionCaptureSession | null = null;
  let reading: { revision: number; done: Promise<void> } | null = null;

  const reset = () => {
    revision++;
    pending = ready = null;
    port.resetFrame();
  };

  async function readVisibility(current: () => boolean): Promise<boolean | null> {
    while (current()) {
      const request = visibility;
      try {
        const visible = await port.isVisible();
        if (request === visibility) return current() ? visible : null;
      } catch (error) {
        if (request === visibility && current()) throw error;
      }
    }
    return null;
  }

  async function park(owner: string) {
    if (token === owner) {
      parking = owner;
      revision++;
      pending = null;
    }
    try {
      await port.park(owner);
      if (token === owner) {
        token = null;
        reset();
      }
    } catch (error) {
      port.report(error);
    } finally {
      if (parking === owner) parking = null;
    }
  }

  async function read(change?: RegionSessionChange) {
    let request = revision;
    const current = () => revision === request;
    let frame: Frame | null = null;
    let session: RegionCaptureSession | null = null;
    try {
      session = await port.readSession();
      if (!current() || !Number.isSafeInteger(session.generation) || session.generation < 0 ||
          session.generation < generation || session.token === parking || !session.token) return;
      if (change && (session.token !== change.token || session.generation !== change.generation)) return;
      if (session.generation === generation && session.token !== token) return;
      if (session.presented) {
        const visible = await readVisibility(current);
        if (!current() || visible === null) return;
        if (!visible) { reset(); return; }
      }
      generation = session.generation;
      lastSelection = token = session.token;
      if (!port.canDecode(session)) { reset(); return; }
      if (pending?.token === token || ready?.token === token) return;
      reset();
      request = revision;
      pending = session;
      const bytes = await port.readFrame(session.token);
      if (!current()) return;
      frame = await port.decode(bytes, session, current);
      if (!current()) return;
      if (frame === null || !port.canDecode(session)) { reset(); return; }
      if (session.presented) {
        const visible = await readVisibility(current);
        if (!current() || visible === null) return;
        if (!visible) { reset(); return; }
      }
      port.showFrame(frame, session, request);
      frame = null;
    } catch (error) {
      if (!current()) return;
      port.report(error);
      const owner = change?.token ?? session?.token;
      if (owner && token === owner) void park(owner);
      else reset();
    } finally {
      if (frame !== null) port.releaseFrame(frame);
    }
  }

  function sync(change?: RegionSessionChange) {
    if (change) {
      if (!Number.isSafeInteger(change.generation) || change.generation < 0 || change.generation < generation) return;
      if (change.generation === generation) {
        if (change.token !== null && (change.token !== token || change.token === parking)) return;
        if (change.token !== null && (pending || (ready && port.matchesLayout(ready)))) return;
      }
      generation = change.generation;
      token = change.token;
      if (token !== null) lastSelection = token;
      reset();
      if (token === null) return;
    }
    if (reading?.revision === revision) return;
    const request = revision;
    const done = read(change);
    reading = { revision: request, done };
    void done.finally(() => {
      if (reading?.done === done) reading = null;
    });
  }

  return {
    sync,
    reset,
    stop() { lastSelection = null; reset(); },
    visibilityChanged() { visibility++; },
    ready: () => ready,
    canStart: () => ready !== null && parking !== ready.token && submitting?.token !== ready.token && port.matchesLayout(ready),
    isCurrent: (expectedRevision: number) => revision === expectedRevision,
    decoded(session: RegionCaptureSession, expectedRevision: number) {
      if (revision !== expectedRevision || pending !== session || !port.canDecode(session)) return false;
      pending = null;
      ready = session;
      if (!session.presented) {
        void port.present(session).catch(error => {
          if (revision !== expectedRevision) return;
          port.report(error);
          void park(session.token);
        });
      }
      return true;
    },
    fail(session: RegionCaptureSession, expectedRevision: number, error: unknown) {
      if (revision !== expectedRevision) return;
      port.report(error);
      void park(session.token);
    },
    cancel() {
      if (!token || parking === token || submitting?.token === token) return false;
      void park(token);
      return true;
    },
    cancelLayout(session: RegionCaptureSession) {
      if (ready !== session) return;
      ready = null;
      void park(session.token);
    },
    async submit(session: RegionCaptureSession, rect: CaptureRect) {
      if (ready !== session || parking === session.token || submitting?.token === session.token || !port.matchesLayout(session)) return false;
      submitting = session;
      let succeeded = false;
      try {
        await port.crop(session.token, rect);
        succeeded = true;
      } catch (error) {
        port.report(error);
      } finally {
        await park(session.token);
        if (submitting === session) submitting = null;
      }
      return succeeded && lastSelection === session.token;
    },
  };
}
