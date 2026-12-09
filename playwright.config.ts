import os from 'node:os';
import path from 'node:path';
import { defineConfig } from '@playwright/test';

export default defineConfig({
  testDir: './tests',
  timeout: 30_000,
  // Los artefactos del runner van al temporal del sistema: las pruebas no dejan residuos en el repositorio.
  outputDir: path.join(os.tmpdir(), 'siys-net-http-playwright'),
  globalSetup: './tests/cache-global-setup.ts',
  globalTeardown: './tests/cache-global-teardown.ts',
});
