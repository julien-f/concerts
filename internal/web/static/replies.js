// With the banner « Réponse à ton message »: back from reading the answer, the browser shows the page it kept, banner
// included; load it again.
addEventListener("pageshow", (event) => {
  if (event.persisted || performance.getEntriesByType("navigation")[0]?.type === "back_forward") location.reload();
});
