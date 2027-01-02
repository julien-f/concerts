// « Ce qui est joint »: the installed app or the browser, and the window's size, in the form feedbackDisplay
// (feedback.go) accepts.
const installed = navigator.standalone || matchMedia("(display-mode: standalone)").matches;
const display = `${installed ? "appli installée" : "navigateur"}, ${innerWidth} × ${innerHeight}`;
document.getElementById("display").value = display;
document.getElementById("display-shown").textContent = display;
for (const id of ["display-label", "display-shown"]) document.getElementById(id).hidden = false;
try {
  sessionStorage.setItem("feedback", "opened"); // for replies.js
} catch {} // storage off or full
