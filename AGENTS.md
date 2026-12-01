# Messages Native

## Stack

To be decided with the agent

Your idea requires a native desktop app for Linux and Mac that is not based on Electron, which means it needs a custom approach outside typical web or mobile frameworks. Choosing the 'other' stack with an architect role allows us to design a suitable structure and technology choices that fit native development and cross-platform compatibility without relying on web technologies. This approach ensures the app can inte

Do not change the stack without being asked. It was chosen with the user before
the first line of code.

## Security rules

- The app must securely handle user authentication tokens without storing passwords locally.
- All message data should be encrypted at rest and in transit to protect user privacy.
- The app should respect user permissions and system security policies on Linux and Mac.
- No user data should be sent to external servers without explicit consent.

## Run contract

Document the single command that runs this project in the README as soon as it exists.

## Conventions

- Small files, one responsibility each. Split a file before it becomes hard to read.
- Explicit names over clever ones. No magic numbers.
- Never commit a secret. Anything sensitive goes in `.env` and stays out of git.
- Say what you are about to do in two lines before writing code.

## Release attribution

- Do not add AI, tool, or agent attribution to commits (including merge and squash commits), pull request titles or descriptions, tag annotations, changelogs, or release notes. This includes `Co-Authored-By:` trailers naming AI or agents, `Generated with ...` footers, `Claude-Session:` trailers, and session URLs.
- Before pushing, merging, or releasing, review the final commit messages and release metadata using [the release review checklist](docs/release-review-checklist.md).
- Remove prohibited attribution from unpushed work before pushing it. If an already-pushed commit in an open pull request contains prohibited attribution, block the merge and ask the user how to remediate it. Do not rewrite pushed history without the user's explicit decision.
- `CLAUDE.md` includes this file. Claude Code attribution is disabled for this repository in `.claude/settings.json`.
