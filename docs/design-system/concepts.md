# Concepts

| concept | on screen | drawn by |
|---|---|---|
| Project | its name | ProjectSwitcher |
| Task | id, then title | TaskLink, TaskRow, TaskHeader |
| Step | Idea, Planned, Built, Reviewed, Ready, Done | Steps |
| Move | You, Agent, a name, Blocked | Mover |
| Now | Now, with no date unless the project has working days | MergeRail, DayBlocks, NextTask, TaskList |
| Step of Now | Can go together, After 6, Ships alone | DayBlocks |
| Size | how big a key or a block is | MergeRail, DayBlocks |
| Candidate | could join Now | CandidateRow |
| Put off | when and why | CandidateRow |
| Working day | the date, left over since, next working day | TaskRow, TaskEdit |
| Finished | what landed, by date | TaskList |
| Request | PR # or MR ! | PrLink, FinishPanel |
| Bundle | tasks that ship together | Bundle |
| Part | part 2 | Steps, Checkbox |
| Sign-off | who has to accept it | SignOff |
| Finding, verdict | fixed, skipped, asks you; proceed, rethink | Findings, Verdict |
| File | debug brief, plan, spike, verdict, findings, handoff, demo | FileList |
| Explain, beat | what one thing is, whole or a part at a time | Document, Segmented |
| Explain run | an explain or an answer while it is made | Notice, MessageBox |
| Audit | its window, verdict and findings | OpenRow, Fold |
| Agent, gate | its task, and the steps of the flow | AgentList, AgentPanel |
| Ask | the agent's question | AskCard, AnsweredAsk |
| Batch | tasks started together | StartForm, Table |
| Service | an app | ServerList, Log |
| Source | GitHub, the tracker | TopBar, Notice |
| Standup | What comes next | StandupPick |
| Change | what happened | ChangeList |
| Setting | what it does, in words | SettingRow, SectionNav |
| Flow | the steps of a task, in order | FlowEditor |
| Pace | Speed | OptionGroup |
| Ceiling | Limits | SettingRow |

An app is a service of `project.md`, a worker or a database included. The screen says "service" only for the key `services` and the command `f10 service`.

Never on screen: viewer, mover, lead, ledger, settle, gate, server.
