// The Day as lanes, one per group. `f10` is the dashboard's interface.
// f10.data is the Day, and f10.onData brings each new copy of it.
// f10.act asks the dashboard for one change, and f10.open shows a task's own card.
(function () {
  var root = document.getElementById("day");
  var status = document.getElementById("status");

  function change(name, args) {
    status.textContent = "";
    // a refused change comes back as an error with the reason
    f10.act(name, args).catch(function (e) {
      status.textContent = e.message;
    });
  }

  function swap(ids, i, by) {
    var out = ids.slice();
    var j = i + by;
    if (j < 0 || j >= out.length) return out;
    var held = out[i];
    out[i] = out[j];
    out[j] = held;
    return out;
  }

  function card(day, task, i) {
    var ids = day.tasks.map(function (t) {
      return t.id;
    });
    var may = function (name) {
      return task.state === "planned" && day.actions.indexOf(name) >= 0;
    };
    return el(
      "div",
      { class: "task " + task.state + (task.id === day.next ? " next" : ""), "data-task": task.id },
      el(
        "button",
        {
          class: "name",
          onclick: function () {
            f10.open(task.id);
          },
        },
        task.title || task.id,
      ),
      task.note && el("p", { class: "note" }, task.note),
      el(
        "div",
        { class: "controls" },
        may("reorder") &&
          el(
            "button",
            {
              "data-act": "earlier",
              disabled: i === 0 && "",
              onclick: function () {
                change("reorder", { tasks: swap(ids, i, -1) });
              },
            },
            "Earlier",
          ),
        may("reorder") &&
          el(
            "button",
            {
              "data-act": "later",
              disabled: i === ids.length - 1 && "",
              onclick: function () {
                change("reorder", { tasks: swap(ids, i, 1) });
              },
            },
            "Later",
          ),
        may("move") &&
          el(
            "button",
            {
              "data-act": "tomorrow",
              onclick: function () {
                change("move", { task: task.id, reason: "moved from the project's page" });
              },
            },
            "Tomorrow",
          ),
      ),
    );
  }

  function draw(day) {
    var names = day.groups.map(function (g) {
      return g.name;
    });
    if (
      day.tasks.some(function (t) {
        return names.indexOf(t.group) < 0;
      })
    ) {
      names.push("");
    }
    var lanes = names.map(function (name) {
      var lane = el("section", { class: "lane", "data-group": name }, el("h2", {}, name || "No group"));
      day.tasks.forEach(function (t, i) {
        if ((names.indexOf(t.group) < 0 ? "" : t.group) === name) lane.append(card(day, t, i));
      });
      return lane;
    });
    var board = el("div", { class: "lanes" });
    lanes.forEach(function (lane) {
      board.append(lane);
    });
    root.replaceChildren(el("h1", {}, "Today, " + day.date), board);
  }

  f10.onData(draw);
  draw(f10.data);
})();
