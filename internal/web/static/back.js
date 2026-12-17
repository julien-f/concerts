// A back link (a.back) goes back in history, view, filters and scroll kept, when the previous page of this tab
// opened this one by a link; else (a notification, a form's result, storage off) it follows its href.
let storage, opened;
try {
  storage = sessionStorage;
  opened = storage.getItem("opened");
  storage.removeItem("opened");
} catch {
  storage = null;
}
addEventListener("click", (event) => {
  const link = event.target.closest("a[href]");
  // A modifier opens another tab or window, which has no previous page.
  if (!link || !storage || event.ctrlKey || event.metaKey || event.shiftKey || event.altKey) return;
  if (link.matches(".back") && opened === location.pathname) {
    event.preventDefault();
    history.back();
  } else
    try {
      storage.setItem("opened", link.pathname);
    } catch {} // full: links keep their href
});
