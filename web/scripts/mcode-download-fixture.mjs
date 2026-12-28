export const mcodeCatalog = {
  version: '1.2.3',
  pubDate: '2026-12-21T19:18:44Z',
  packages: ['macos-arm64', 'macos-x64', 'windows-x64'].map((id) => {
    const [os, arch] = id.split('-');
    const filename = `Mcode-1.2.3-${arch}.${os === 'macos' ? 'dmg' : 'exe'}`;
    const path = `/mcode/releases/1.2.3/${filename}`;
    return {
      id,
      os,
      arch,
      filename,
      size: 250000000,
      sha256: 'a'.repeat(64),
      url: `https://download.meta-api.vip${path}`,
      directUrl: `https://meta-api.com${path}`,
      backupUrl: `https://github.com/Raymi-Labs/yuanheng-switch/releases/download/mcode-v1.2.3/${filename}`,
    };
  }),
};
