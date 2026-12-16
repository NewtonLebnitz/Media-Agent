# Contributing

[Home](README.md) · [Roadmap](ROADMAP.md) · [Testing](tests/README.md)

## Report a problem

Describe what you did, what you expected and what happened. Include the relevant Windows, PowerShell, Python and tool versions. Run `.\media.ps1 doctor` and share only the details needed to reproduce the issue.

Use a small sample you can share. Remove personal paths, project names and private content. Keep recordings, full logs, credentials, chat history and local preview URLs out of public reports. Arrange a private channel with the maintainer before sharing a sensitive report.

## Suggest a feature

Give a real task, the step where you got stuck and an example of a good result. For example, “I want captions from another draft. Two lines were removed from my cut. Show me which captions no longer match before replacing anything.”

## Propose a change

1. Create a branch from `main`. Keep the change focused and preserve originals and earlier versions.
2. Reproduce the issue in an isolated test copy. Add a test that would catch it. Keep recovery, concurrency and interruption tests away from live projects.
3. Run the [quick checks](tests/README.md). Run the full suite for changes to storage, project isolation, version history or recovery. Inspect actual outputs for media changes.
4. Update examples and help in plain English. Review `git status --short` and `git diff --cached` for private data.
5. Explain the change, how you tested it, what passed and what remains unverified in the pull request.

Discuss new dependencies, services, models or privileges before adding them. Explain the expected benefit, resource costs, data flow and how users can opt out.
