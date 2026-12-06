module.exports = {
  branches: [
    "main",
    {
      name: "dev",
      prerelease: true,
    },
  ],
  plugins: [
    [
      "@semantic-release/commit-analyzer",
      {
        releaseRules: [
          {
            type: "feat",
            release: "minor",
          },
          {
            type: "fix",
            release: "patch",
          },
          {
            type: "perf",
            release: "patch",
          },
          {
            type: "revert",
            release: "patch",
          },
        ],
      },
    ],
    [
      "@semantic-release/release-notes-generator",
      {
        preset: "conventionalcommits",
        presetConfig: {
          types: [
            {
              type: "feat",
              section: "Features",
              hidden: false,
            },
            {
              type: "fix",
              section: "Bug Fixes",
              hidden: false,
            },
            {
              type: "perf",
              section: "Performance",
              hidden: false,
            },
            {
              type: "revert",
              section: "Reverts",
              hidden: false,
            },
            {
              type: "build",
              hidden: true,
            },
            {
              type: "chore",
              hidden: true,
            },
            {
              type: "ci",
              hidden: true,
            },
            {
              type: "docs",
              hidden: true,
            },
            {
              type: "refactor",
              hidden: true,
            },
            {
              type: "test",
              hidden: true,
            },
          ],
        },
      },
    ],
    [
      "@semantic-release/changelog",
      {
        changelogFile: "CHANGELOG.md",
      },
    ],
    [
      "@semantic-release/npm",
      {
        pkgRoot: "packages/cli",
        npmPublish: process.env.GITHUB_REF_NAME === "main",
      },
    ],
    [
      "@semantic-release/git",
      {
        assets: [
          "CHANGELOG.md",
          "packages/cli/package.json",
          "packages/cli/package-lock.json",
        ],
        message: "chore(release): ${nextRelease.version} [skip ci]\n\n${nextRelease.notes}",
      },
    ],
    [
      "@semantic-release/github",
      {
        successComment: false,
      },
    ],
  ],
};
