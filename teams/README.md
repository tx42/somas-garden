# Submit your group's agent

1. [Fork the simulator](https://github.com/AhHamedi/somas-garden/fork) once per group and invite your teammates.
2. In your assigned folder (e.g. `teams/group-3/`), set your team name in `team.json`. Add either `agent.go` using the [Go starter](../public/society-example.go) or a visual behaviour in `builder.json`.
3. From the repo root, run `npm ci` and `npm run check:agents`. To play locally, run `npm run dev` and open the [group roster](http://127.0.0.1:8787/?groups).
4. Open a pull request to `AhHamedi/somas-garden:main` containing only your group's folder.

For Go agents, define `Decide` in `agent.go`. Put helpers such as `voting.go` beside it, all in `package main`. Use lowercase filenames starting with a letter, with letters, digits or underscores after it. Avoid `wrapper.go`, `_test.go` files and Windows device names. The Go sources together may total 64 KiB.

To try an unpublished team, open **New world → Choose Amoeboids → Edit behaviour → Go code** and select its Go files together. For an offline match, import all teams into the same local game.

[Agent API](../docs/AGENT_API.md) · [Local setup](../README.md#run-locally)
