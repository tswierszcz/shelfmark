import { defineConfig } from '@playwright/test';
import base from './playwright.config';

const servers = Array.isArray(base.webServer) ? base.webServer : [base.webServer!];
const mockURL = `http://localhost:${process.env.E2E_EXTERNAL_APIS_MOCK_PORT ?? 3199}`;
export default defineConfig({
  ...base,
  webServer: [servers[0], {
    ...servers[1],
    env: {
      ...servers[1].env,
      CLASSIFICATION_MODE: 'organization',
      OPENROUTER_API_KEY: '',
      DEPENDENCY_TRACK_API_URL: mockURL,
      DEPENDENCY_TRACK_UI_URL: 'https://dt-ui.example.test',
      DEPENDENCY_TRACK_API_KEY: 'e2e-dt-key',
      DEPENDENCY_TRACK_INSTANCE_ID: 'e2e-dt',
      DEPENDENCY_TRACK_ALLOW_HTTP: 'true',
      DEPENDENCY_TRACK_SYNC_INTERVAL: '',
    },
  }],
});
