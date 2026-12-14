// Marks the current tab.
for (const a of document.querySelectorAll(".op-tabs a")) {
  if (location.pathname.startsWith(a.pathname)) a.setAttribute("aria-current", "page");
}

// Every notice gets a close button, including those htmx swaps in.
htmx.onLoad((root) => {
  const notices = [...root.querySelectorAll(".op-notice")];
  if (root.matches(".op-notice")) notices.push(root);
  for (const notice of notices) {
    if (notice.querySelector(":scope > .op-notice__close, :scope > li > .op-notice__close")) continue;
    const close = document.createElement("button");
    close.type = "button";
    close.className = "op-notice__close";
    close.title = "Close";
    close.setAttribute("aria-label", "Close");
    close.addEventListener("click", () => notice.remove());
    // A list notice can only hold items.
    if (notice.matches("ul, ol")) {
      const item = document.createElement("li");
      item.append(close);
      notice.append(item);
    } else {
      notice.append(close);
    }
  }
});

// A webhook event group's box ticks or clears all its events.
for (const group of document.querySelectorAll("[data-event-group]")) {
  const all = group.querySelector("legend input");
  const events = [...group.querySelectorAll("input[name=events]")];
  const sync = () => {
    const n = events.filter((e) => e.checked).length;
    all.checked = n === events.length;
    all.indeterminate = n > 0 && n < events.length;
  };
  all.addEventListener("change", () => {
    for (const e of events) e.checked = all.checked;
  });
  for (const e of events) e.addEventListener("change", sync);
  sync();
}
