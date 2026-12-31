# FlowEditor

The steps of a flow, in order. Picking one opens its options, and Earlier, Later and Remove. Changes wait for Save, since a flow half rearranged must not run. A step that cannot stand where it is says so there.

- It knows no step by name. The words, the options and the place of each come from the daemon, and so does what is wrong.
- Earlier and Later keep the focus, also at an end, where they are off. Each move is read out: "Review, step 3 of 6".
- After Remove the focus goes to the step that took the place, and a new step has it.
- A new step goes after the open one, and never past the one that stands last.
- An argument no option says is written out and kept.
- "Shown as" is there for a step the flow has twice.
- On a phone the steps are a list, one under the other.
