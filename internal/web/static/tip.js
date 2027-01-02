// With a tip: « Fermer » deletes its form, focus included; the focus goes to the list below first.
document.querySelector("form.banner").addEventListener("htmx:beforeSwap", (event) => {
  if (!event.detail.shouldSwap) return;
  const list = document.getElementById("concerts");
  list.tabIndex = -1;
  list.focus({ preventScroll: true });
});
