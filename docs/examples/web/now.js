// Now as lanes, one per group. `f10` is f10 web's interface.
// f10.data is Now, and f10.onData brings each new copy of it.
// f10.act asks f10 web for one change, and f10.open shows a task's own card.
(function () {
  var root = document.getElementById("now");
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

  function card(now, task, i) {
    var ids = now.tasks.map(function (t) {
      return t.id;
    });
    var may = function (name) {
      return task.state === "planned" && now.actions.indexOf(name) >= 0;
    };
    return el(
      "div",
      { class: "task " + task.state + (task.id === now.next ? " next" : ""), "data-task": task.id },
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
        may("putOff") &&
          el(
            "button",
            {
              "data-act": "put-off",
              onclick: function () {
                change("putOff", { task: task.id, reason: "put off from the project's page" });
              },
            },
            "Put off",
          ),
      ),
    );
  }

  // what finished since the newest proposal, and how many tasks were put off
  function sum(now) {
    var since = now.finishedSince ? " since " + new Date(now.finishedSince).toLocaleString() : "";
    var off = now.held.filter(function (h) {
      return h.putOff;
    }).length;
    return el("p", { class: "sum" }, now.finishedCount + " finished" + since + ", " + off + " put off");
  }

  function draw(now) {
    var names = now.groups.map(function (g) {
      return g.name;
    });
    if (
      now.tasks.some(function (t) {
        return names.indexOf(t.group) < 0;
      })
    ) {
      names.push("");
    }
    var lanes = names.map(function (name) {
      var lane = el("section", { class: "lane", "data-group": name }, el("h2", {}, name || "No group"));
      now.tasks.forEach(function (t, i) {
        if ((names.indexOf(t.group) < 0 ? "" : t.group) === name) lane.append(card(now, t, i));
      });
      return lane;
    });
    var board = el("div", { class: "lanes" });
    lanes.forEach(function (lane) {
      board.append(lane);
    });
    root.replaceChildren(sum(now), board);
  }

  f10.onData(draw);
  draw(f10.data);
})();
