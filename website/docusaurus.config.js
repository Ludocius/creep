// The creep documentation site (ADR 0042), published to GitHub Pages from
// main by .github/workflows/pages.yml. No analytics, no external scripts or
// fonts: the site follows creep's own rule of no telemetry.
const {themes} = require('prism-react-renderer');

const repo = 'https://github.com/Ludocius/creep';

/** @type {import('@docusaurus/types').Config} */
module.exports = {
  title: 'creep',
  tagline: 'Find vulnerabilities in your own code with the model you have, and see what it did not check.',
  url: 'https://ludocius.github.io',
  baseUrl: '/creep/',
  trailingSlash: true,
  favicon: 'img/icon.svg',
  onBrokenLinks: 'throw',
  onBrokenAnchors: 'throw',
  onDuplicateRoutes: 'throw',
  markdown: {
    hooks: {onBrokenMarkdownLinks: 'throw', onBrokenMarkdownImages: 'throw'},
  },
  i18n: {defaultLocale: 'en', locales: ['en']},
  presets: [
    [
      'classic',
      /** @type {import('@docusaurus/preset-classic').Options} */
      ({
        docs: {
          routeBasePath: '/',
          sidebarPath: require.resolve('./sidebars.js'),
          editUrl: `${repo}/edit/main/website/`,
        },
        blog: false,
        theme: {customCss: require.resolve('./src/css/custom.css')},
      }),
    ],
  ],
  themeConfig:
    /** @type {import('@docusaurus/preset-classic').ThemeConfig} */
    ({
      colorMode: {respectPrefersColorScheme: true},
      navbar: {
        title: 'creep',
        logo: {alt: 'creep', src: 'img/icon.svg'},
        items: [
          {type: 'docSidebar', sidebarId: 'guide', position: 'left', label: 'Guide'},
          {to: '/commands/', label: 'Commands', position: 'left'},
          {href: `${repo}/releases`, label: 'Releases', position: 'right'},
          {href: repo, label: 'GitHub', position: 'right'},
        ],
      },
      footer: {
        style: 'dark',
        links: [
          {
            title: 'Design',
            items: [
              {label: 'Architecture', href: `${repo}/blob/main/docs/architecture.md`},
              {label: 'Threat model', href: `${repo}/blob/main/docs/threat-model.md`},
              {label: 'Decision records', href: `${repo}/tree/main/docs/adr`},
            ],
          },
          {
            title: 'Project',
            items: [
              {label: 'Security policy', href: `${repo}/blob/main/SECURITY.md`},
              {label: 'Contributing', href: `${repo}/blob/main/CONTRIBUTING.md`},
              {label: 'Issues', href: `${repo}/issues`},
            ],
          },
        ],
        copyright: 'creep is licensed under Apache-2.0.',
      },
      prism: {theme: themes.github, darkTheme: themes.dracula, additionalLanguages: ['bash', 'yaml', 'json']},
    }),
};
