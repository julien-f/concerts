// With the banner « Réponse à ton message »: back from the feedback page (feedback.js marks it opened), the browser shows
// the page it kept, banner included; load it again. Not back from another page: a reload loses back.js's `opened`.
const back = performance.getEntriesByType("navigation")[0]?.type === "back_forward";
try {
  if (!back) sessionStorage.removeItem("feedback"); // the answer is newer than that visit
  addEventListener("pageshow", (event) => {
    if ((back || event.persisted) && sessionStorage.getItem("feedback")) location.reload();
  });
} catch {} // storage off: the banner stays until the next page
