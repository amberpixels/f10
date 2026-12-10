# Step · capture-adapter - create a task when `f10 task create` cannot

Its commands are in the procedure (`f10 workbook step:capture-adapter`), which the skill prints or names.

- **Render the draft for the tracker**: GFM on GitHub or GitLab, blocks for a Notion adapter, no markdown on Jira Cloud, plain paragraphs elsewhere.
- **The adapter** sets the properties, labels and status itself.
- **Record the task**, which f10 cannot see: `f10-state.sh task <id> <url>` (the parent's for a split), then `f10-state.sh set capture done`.
- **A split** links subtasks through the tracker's parent link or **parent** adapter, else a checklist in the parent's body.
