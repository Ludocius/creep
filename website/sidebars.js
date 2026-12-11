// One sidebar: the newcomer's path first, then the reference.
/** @type {import('@docusaurus/plugin-content-docs').SidebarsConfig} */
module.exports = {
  guide: [
    'intro',
    'install',
    'first-scan',
    'models',
    'reading-results',
    'exit-codes',
    'ci',
    'mcp',
    'privacy',
    'troubleshooting',
    {
      type: 'category',
      label: 'Command reference',
      link: {type: 'doc', id: 'commands/index'},
      items: [
        'commands/flags',
        'commands/init',
        'commands/doctor',
        'commands/scan',
        'commands/estimate',
        'commands/why',
        'commands/accept',
        'commands/reproduce',
        'commands/clean',
        'commands/resume',
        'commands/version',
        'commands/config',
        'commands/bench',
        'commands/mcp',
        'commands/recipe',
        'commands/help',
      ],
    },
  ],
};
