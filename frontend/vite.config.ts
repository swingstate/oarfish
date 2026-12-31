import { readFileSync, writeFileSync } from 'node:fs';
import { resolve, sep } from 'node:path';
import { defineConfig, type Plugin } from 'vitest/config';
import { svelte } from '@sveltejs/vite-plugin-svelte';
import { svelteTesting } from '@testing-library/svelte/vite';

// Production output goes straight into the Go embed directory.
const embedDir = resolve(import.meta.dirname, '../backend/internal/web/dist');

// emptyOutDir wipes the tracked .gitkeep that keeps the Go embed pattern valid
// on a fresh checkout, so put it back after every build.
const keepEmbedDir: Plugin = {
  name: 'oarfish-keep-embed-dir',
  apply: 'build',
  closeBundle() {
    writeFileSync(resolve(embedDir, '.gitkeep'), '');
  },
};

// The development scenario modes (src/dev/updateMock.ts, src/dev/servicesMock.ts, src/dev/metricsMock.ts,
// src/dev/settingsMock.ts, src/dev/filesMock.ts, src/dev/storageMock.ts, src/dev/accountMock.ts,
// src/dev/publishMock.ts)
// must never reach a release: the build fails if their marker or the name of an
// installer is in any output file.
const devMockMarker = 'oarfish-dev-mock';
const noDevMock: Plugin = {
  name: 'oarfish-no-dev-mock',
  apply: 'build',
  generateBundle(_options, bundle) {
    for (const [file, out] of Object.entries(bundle)) {
      const text = out.type === 'chunk' ? out.code : typeof out.source === 'string' ? out.source : new TextDecoder().decode(out.source);
      if (
        text.includes(devMockMarker) ||
        text.includes('installUpdateMock') ||
        text.includes('installServicesMock') ||
        text.includes('installMetricsMock') ||
        text.includes('installSettingsMock') ||
        text.includes('installFilesMock') ||
        text.includes('installStorageMock') ||
        text.includes('installAccountMock') ||
        text.includes('installPublishMock')
      ) {
        this.error(`${file} contains the development scenario mode; it must not be in a production build`);
      }
    }
  },
};

// The release notes of the version being built, from release/notes/<version>.md
// (the same file the release workflow publishes as the GitHub release body),
// emitted as /release-notes.txt next to index.html. The About page shows them
// in its "Was ist neu" dialog. VERSION comes from the Makefile and the release
// workflow; a build without it (CI, the dev server) embeds nothing. Only an
// exact match embeds: a development build (git describe with a commit suffix)
// has no notes file of its own and must not show the notes of an older
// release. The text is first-party and reviewed with the release; the size
// bound matches the update path (maxNotesBytes in internal/updater).
const notesDir = resolve(import.meta.dirname, '../release/notes');
const maxNotesBytes = 4096;
// The version names a file: letters, digits and . _ + - only, so no separator
// can leave the notes directory (the same rule as lib/version.ts plausible).
const plausibleVersion = /^[0-9A-Za-z._+-]{1,64}$/;

/** Cuts the text at maxBytes, on a character boundary (plainNotes bound). */
function capNotes(text: string, maxBytes: number): string {
  const encoder = new TextEncoder();
  let out = '';
  let bytes = 0;
  for (const ch of text) {
    const n = encoder.encode(ch).length;
    if (bytes + n > maxBytes) break;
    bytes += n;
    out += ch;
  }
  return out;
}

const releaseNotes: Plugin = {
  name: 'oarfish-release-notes',
  apply: 'build',
  generateBundle() {
    const version = (process.env.VERSION ?? '').replace(/^v/, '');
    if (!plausibleVersion.test(version)) return;
    const file = resolve(notesDir, `${version}.md`);
    if (!file.startsWith(notesDir + sep)) return;
    let text: string;
    try {
      text = readFileSync(file, 'utf8');
    } catch {
      return; // no notes file for this version: the build embeds none
    }
    this.emitFile({ type: 'asset', fileName: 'release-notes.txt', source: capNotes(text, maxNotesBytes) });
  },
};

export default defineConfig({
  plugins: [svelte(), svelteTesting(), keepEmbedDir, noDevMock, releaseNotes],
  build: {
    outDir: embedDir,
    emptyOutDir: true,
  },
  server: {
    proxy: {
      '/healthz': 'http://127.0.0.1:8484',
      '/api': 'http://127.0.0.1:8484',
    },
  },
  test: {
    environment: 'jsdom',
    include: ['src/**/*.test.ts'],
    setupFiles: ['src/test-setup.ts'],
  },
});
