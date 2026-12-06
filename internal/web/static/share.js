// « Partager »: the device's share sheet where there is one, else the link's wa.me (ADR 0010).
document.addEventListener("click", (event) => {
  const link = event.target.closest("a[data-share-text]");
  if (!link || !navigator.share) return;
  event.preventDefault();
  // Rejects when the user closes the sheet: nothing to do.
  navigator.share({ text: link.dataset.shareText, url: link.dataset.shareUrl }).catch(() => {});
});

// « Copier l'adresse » (button[data-copy] naming its field): shown where the clipboard can be written, it tells
// the field's status region (id "<field>-status").
for (const button of document.querySelectorAll("button[data-copy]")) {
  if (!navigator.clipboard?.writeText) continue;
  button.hidden = false;
  button.addEventListener("click", () => {
    const field = document.getElementById(button.dataset.copy);
    const status = document.getElementById(`${button.dataset.copy}-status`);
    navigator.clipboard.writeText(field.value).then(
      () => (status.textContent = "Adresse copiée."),
      () => {
        field.select(); // to copy by hand
        status.textContent = "Copie impossible ici : l'adresse est sélectionnée, copie-la.";
      },
    );
  });
}
