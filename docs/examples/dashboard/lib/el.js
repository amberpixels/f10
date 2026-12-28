// A small DOM helper, standing in for whatever library a project brings.
// A library is a file in the dashboard directory, loaded by a script tag
// before the page's own script. It must be a classic script, not a module.
window.el = function (tag, attrs) {
  var node = document.createElement(tag);
  Object.keys(attrs || {}).forEach(function (key) {
    if (key === "onclick") node.addEventListener("click", attrs[key]);
    else if (attrs[key] !== false && attrs[key] != null) node.setAttribute(key, attrs[key]);
  });
  for (var i = 2; i < arguments.length; i++) {
    var child = arguments[i];
    if (child != null && child !== false) node.append(child);
  }
  return node;
};
