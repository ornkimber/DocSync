const folder = document.getElementById('folder');
document.getElementById('copy').addEventListener('click', async () => {
  const status = document.getElementById('copy-status');
  try {
    await navigator.clipboard.writeText(folder.value);
    status.textContent = 'Folder copied.';
  } catch {
    folder.focus();
    folder.select();
    status.textContent = 'Right-click the selected folder path and choose Copy.';
  }
});
