# tasktracker

Tiny dead-simple filesystem-based task tracker.

Tasks are folders, status is the folder name.

![the board](docs/board.png)

## Layout

```
.tasktracker/
  backlog/
  todo/TASK-0007/{desc.md, screenshot-01.png}
  in-progress/TASK-0003/desc.md
  done/TASK-0001/desc.md
  postponed/
```

`desc.md` is YAML frontmatter + markdown:

```markdown
---
title: Character falls through the floor on level 2
type: bug
priority: high
labels: [physics, level-2]
order: 1000
parent: TASK-0002
blockedBy: [TASK-0004]
---

After a jump near the wall the character falls through the floor.

![moment of the fall](screenshot-01.png)
```

## Run

```sh
task build
./tt init
./tt serve
```

## Agent

`tt init` appends a block between `<!-- tasktracker:start -->` and `<!-- tasktracker:end -->` to `AGENTS.md`: where tasks are, how to take one, how to finish it. Re-running updates only that block.
