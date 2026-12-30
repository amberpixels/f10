# PickList

Rows a text field chooses from while it keeps the focus. A row is an id and a title, with a second line where one helps.

- The first row is marked, or none where Enter means something else to the field. The arrows move the mark, and Enter picks.
- The mark stays on its row when others arrive.
- A row that does something, such as asking the tracker, has a search mark in place of an id. While it works it stays and cannot be picked.
- What failed, or that nothing was found, is one line under the rows.
- It draws no edge of its own, because it lies in a Finder or in the list of a MentionField.
