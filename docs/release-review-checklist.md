# Release review checklist

Complete this review before pushing or merging release work, creating a release tag, or publishing release notes.

- [ ] Commit subjects, bodies, and trailers contain no AI, tool, or agent attribution. Check ordinary, merge, and squash messages for forms such as `Co-Authored-By:` naming AI/agents, `Generated with ...`, `Claude-Session:`, and session URLs.
- [ ] The pull request title and description contain no AI, tool, or agent attribution, including session links.
- [ ] Tag annotations, changelog entries, and release notes contain no AI, tool, or agent attribution.
- [ ] Remove prohibited attribution from unpushed local work before pushing it; correct PR titles/descriptions and release metadata before merge or publication.
- [ ] If a pushed commit in an open pull request contains prohibited attribution, block the merge and ask the user how to remediate it. Do not rewrite pushed history without the user's explicit decision.

Claude Code's project attribution setting is disabled in `.claude/settings.json`. Review the actual commit and release metadata anyway; other tools and manual edits are not controlled by that setting.
