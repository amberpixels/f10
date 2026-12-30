# Settings, to build

Screens: https://claude.ai/artifact/BQv4RY4iLApn4jeaXrjF8c#page-settings

How the page behaves is under Settings in `behaviour.md`.
These are the guides of its new components.
Each has a `preview.html` in its folder, and its guide becomes the folder's `README.md` once the component is built.
SettingList has a guide already, for the page that only reads: this one replaces it.

## SettingRow

One setting: what it does, its control, and how it stands.

- At its default: nothing. Changed: Reset, which names the default. Taken from you: Your default. Just changed: Saved, with Undo.
- The label says what happens, in words, never the key.
- `error` sits under the control. A change that acts with nobody watching asks first, under the row.
- `stack` puts a wide control under the label.

## SettingList

Settings that belong together, with an optional title and one line.

## SectionNav

The sections of Settings: this project's, then yours. A cross marks a section with a problem. On a phone it is a page of its own.

## Switch

One setting, on or off, saved at once. The word says which. In a list to tick or a form with a button, use Checkbox.

## Choices

Several out of a few short ones: days, statuses, steps. Past eight, or with explanations, use a list of Checkbox.

## FlowEditor

The steps of a flow, in order. Picking one opens its options, and Earlier, Later and Remove. Changes wait for Save, since a flow half rearranged must not run. A step that cannot stand where it is says so there.

## ModelTable

Which model and effort each step runs on. The first row is for every step, and Same follows it.
