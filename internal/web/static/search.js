// See search.html.
let sending = 0; // answers on their way
let stale = false; // one was, since the search left
let dropped = false;
const isAnswer = (event) => event.detail.requestConfig.elt.closest(".statuses");

function again() {
  if (!dropped || sending) return;
  dropped = false;
  setTimeout(() => htmx.trigger("#q", "again")); // once htmx is done with the current request
}

document.addEventListener("htmx:beforeRequest", (event) => {
  if (isAnswer(event)) sending++;
  stale = sending > 0;
});
document.addEventListener("htmx:beforeSwap", (event) => {
  if (isAnswer(event) || !stale) return;
  event.detail.shouldSwap = false;
  dropped = true;
  again();
});
document.addEventListener("htmx:afterRequest", (event) => {
  if (!isAnswer(event)) return;
  sending--;
  again();
});
