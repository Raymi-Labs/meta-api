/*
Copyright (C) 2025 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/

import assert from 'node:assert/strict';
import fs from 'node:fs/promises';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { test } from 'bun:test';
import {
  buildOAuthStatePath,
  hasTurnstileOAuthProviders,
} from '../src/helpers/oauthTurnstile.js';

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const repoRoot = path.resolve(__dirname, '..');

test('buildOAuthStatePath encodes aff and turnstile query parameters safely', () => {
  assert.equal(buildOAuthStatePath('', ''), '/api/oauth/state');
  assert.equal(buildOAuthStatePath('  ', '  '), '/api/oauth/state');
  assert.equal(
    buildOAuthStatePath('INV123', ''),
    '/api/oauth/state?aff=INV123',
  );
  assert.equal(
    buildOAuthStatePath('', 'tok+abc/123='),
    '/api/oauth/state?turnstile=tok%2Babc%2F123%3D',
  );
  assert.equal(
    buildOAuthStatePath(' INV123 ', ' tok-xyz '),
    '/api/oauth/state?aff=INV123&turnstile=tok-xyz',
  );
});

test('hasTurnstileOAuthProviders covers registration-capable providers and excludes Telegram/Passkey only', () => {
  assert.equal(hasTurnstileOAuthProviders({}), false);
  assert.equal(
    hasTurnstileOAuthProviders({
      telegram_oauth: true,
      passkey_login: true,
    }),
    false,
  );
  assert.equal(hasTurnstileOAuthProviders({ github_oauth: true }), true);
  assert.equal(hasTurnstileOAuthProviders({ wechat_login: true }), true);
  assert.equal(
    hasTurnstileOAuthProviders({
      custom_oauth_providers: [{ id: 1, slug: 'google' }],
    }),
    true,
  );
});

test('auth form contracts match Turnstile scope: password login exempt, OAuth & reset protected', async () => {
  const [loginSrc, registerSrc, resetSrc] = await Promise.all([
    fs.readFile(
      path.join(repoRoot, 'src/components/auth/LoginForm.jsx'),
      'utf8',
    ),
    fs.readFile(
      path.join(repoRoot, 'src/components/auth/RegisterForm.jsx'),
      'utf8',
    ),
    fs.readFile(
      path.join(repoRoot, 'src/components/auth/PasswordResetForm.jsx'),
      'utf8',
    ),
  ]);

  // Password login submits cleanly without a Turnstile query parameter.
  assert.ok(loginSrc.includes("API.post('/api/user/login'"));
  assert.ok(!loginSrc.includes('/api/user/login?turnstile='));

  // Login OAuth renders Turnstile only when OAuth/WeChat providers exist and resets on failure.
  assert.ok(loginSrc.includes('hasTurnstileOAuthProviders'));
  assert.ok(loginSrc.includes('requireTurnstileForOAuth'));
  assert.ok(loginSrc.includes('resetTurnstileToken'));

  // Register OAuth & WeChat enforce and pass Turnstile and reset on completion/failure.
  assert.ok(registerSrc.includes('requireTurnstileForOAuth'));
  assert.ok(registerSrc.includes("params.set('turnstile', turnstileToken)"));

  // Password reset uses StatusContext, encodes params via axios params, and resets Turnstile in finally.
  assert.ok(resetSrc.includes('StatusContext'));
  assert.ok(resetSrc.includes("API.get('/api/reset_password', { params })"));
  assert.ok(resetSrc.includes('resetTurnstileToken'));
});
