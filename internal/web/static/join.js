// The invitation's forms: their buttons are disabled once one is sent, since on a slow network a second tap
// cancels the first join, whose response is then lost (the server signs such a replay in again).
document.addEventListener("submit", (event) => {
  const buttons = [...event.target.elements].filter((el) => el.type === "submit");
  // After the event: a submitter disabled sooner would be left out of the form data.
  setTimeout(() => buttons.forEach((button) => (button.disabled = true)));
});

// Back from the next page (back-forward cache), the buttons work again.
addEventListener("pageshow", (event) => {
  if (!event.persisted) return;
  for (const button of document.querySelectorAll("button[disabled]")) button.disabled = false;
});
