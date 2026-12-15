# EV-3: Blank names in the greeting

OPEN

Running `greet --name ""` prints `Hello, !`, with nobody greeted. It used to be impossible to see this, because the script that calls greet always passed a name, and since last week it passes an empty one for anonymous visitors. They should be greeted as the world, as `greet` with no flag does.
