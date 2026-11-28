import { EventEmitter } from 'node:events';
import { mkdtempSync, readFileSync, rmSync } from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { NativeChannel } from './native-windows-surface-common.mjs';

export function nativeChannelFixture(t, { performanceMode = false } = {}) {
  const root = mkdtempSync(path.join(os.tmpdir(), 'dzc-native-channel-'));
  const child = new EventEmitter(), writes = [];
  child.pid = 123;
  child.stdout = new EventEmitter();
  child.stderr = new EventEmitter();
  child.stdin = new EventEmitter();
  child.stdin.write = text => { child.lastInput = JSON.parse(text); writes.push(child.lastInput); };
  const launch = (executable, argv) => { child.argv = argv; return child; };
  const channel = new NativeChannel('not-executed-python', root, 'source', 12345, { performanceMode, launch });
  const receipt = () => JSON.parse(readFileSync(path.join(root, 'native-target.process.json'), 'utf8'));
  t.after(async () => {
    if (!channel.record.stdio_close?.observed) {
      child.stdout.emit('end');
      child.emit('exit', 0, null);
      child.emit('close', 0, null);
    }
    try {
      await channel.closed;
      channel.finish();
    } finally {
      rmSync(root, { recursive: true, force: true });
    }
  });
  return { channel, child, writes, receipt };
}
