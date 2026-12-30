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

export function buildOAuthStatePath(affCode = '', turnstileToken = '') {
  const params = new URLSearchParams();
  const trimmedAff = typeof affCode === 'string' ? affCode.trim() : '';
  const trimmedTurnstile =
    typeof turnstileToken === 'string' ? turnstileToken.trim() : '';
  if (trimmedAff) {
    params.set('aff', trimmedAff);
  }
  if (trimmedTurnstile) {
    params.set('turnstile', trimmedTurnstile);
  }
  const query = params.toString();
  return query ? `/api/oauth/state?${query}` : '/api/oauth/state';
}

export function hasTurnstileOAuthProviders(status = {}) {
  const customProviders = Array.isArray(status?.custom_oauth_providers)
    ? status.custom_oauth_providers
    : [];
  return Boolean(
    status?.github_oauth ||
      status?.discord_oauth ||
      status?.oidc_enabled ||
      status?.wechat_login ||
      status?.linuxdo_oauth ||
      customProviders.length > 0,
  );
}
