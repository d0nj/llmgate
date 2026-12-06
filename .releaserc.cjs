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
              effect: "bump",
            },
            {
              type: "fix",
              section: "Bug Fixes",
              effect: "bump",
            },
            {
              type: "perf",
              section: "Performance",
              effect: "bump",
            },
            {
              type: "revert",
              section: "Reverts",
              effect: "bump",
            },
            {
              type: "build",
              section: "Build System",
              effect: "hidden",
            },
            {
              type: "chore",
              section: "Miscellaneous Chores",
              effect: "hidden",
            },
            {
              type: "ci",
              section: "Continuous Integration",
              effect: "hidden",
            },
            {
              type: "docs",
              section: "Documentation",
              effect: "hidden",
            },
            {
              type: "refactor",
              section: "Code Refactoring",
              effect: "hidden",
            },
            {
              type: "style",
              section: "Styles",
              effect: "hidden",
            },
            {
              type: "test",
              section: "Tests",
              effect: "hidden",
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
