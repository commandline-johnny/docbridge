// MAX_FILE_MB must match the server's MAX_FILE_MB env var default (50).
// If you change the server default, update this constant too.
const MAX_FILE_MB = 50;
const MAX_FILE_BYTES = MAX_FILE_MB * 1024 * 1024;

const dropZone   = document.getElementById('drop-zone');
const fileInput  = document.getElementById('file-input');
const fileInfo   = document.getElementById('file-info');
const fileName   = document.getElementById('file-name');
const clearBtn   = document.getElementById('clear-btn');
const formatRow  = document.getElementById('format-row');
const fmtPdf     = document.getElementById('fmt-pdf');
const fmtDocx    = document.getElementById('fmt-docx');
const convertBtn = document.getElementById('convert-btn');
const spinner    = document.getElementById('spinner');
const errorMsg   = document.getElementById('error-msg');

let selectedFile = null;

// === File Selection ===

dropZone.addEventListener('click', () => fileInput.click());
dropZone.addEventListener('keydown', e => { if (e.key === 'Enter' || e.key === ' ') fileInput.click(); });
fileInput.addEventListener('change', () => handleFile(fileInput.files[0]));

dropZone.addEventListener('dragover', e => { e.preventDefault(); dropZone.classList.add('drag-over'); });
dropZone.addEventListener('dragleave', () => dropZone.classList.remove('drag-over'));
dropZone.addEventListener('drop', e => {
  e.preventDefault();
  dropZone.classList.remove('drag-over');
  handleFile(e.dataTransfer.files[0]);
});

clearBtn.addEventListener('click', resetUI);

function handleFile(file) {
  if (!file) return;

  const ext = file.name.split('.').pop().toLowerCase();
  if (!['pdf', 'docx', 'doc'].includes(ext)) {
    showError("Unsupported file type. Please upload a PDF, .docx, or .doc file.");
    return;
  }

  if (file.size > MAX_FILE_BYTES) {
    showError(`File is too large. Maximum size is ${MAX_FILE_MB} MB.`);
    return;
  }

  selectedFile = file;
  fileName.textContent = file.name;
  fileInfo.classList.remove('hidden');
  formatRow.classList.remove('hidden');
  convertBtn.classList.remove('hidden');
  dropZone.classList.add('hidden');
  hideError();

  // Auto-select output format and disable the invalid direction.
  // The server also enforces this — disabling here is purely UX.
  if (ext === 'pdf') {
    fmtDocx.checked = true;
    fmtDocx.disabled = false;
    fmtPdf.checked = false;
    fmtPdf.disabled = true;
  } else {
    fmtPdf.checked = true;
    fmtPdf.disabled = false;
    fmtDocx.checked = false;
    fmtDocx.disabled = true;
  }
}

// === Conversion ===

convertBtn.addEventListener('click', async () => {
  if (!selectedFile) return;

  const format = document.querySelector('input[name="format"]:checked')?.value;
  if (!format) {
    showError("Please select an output format.");
    return;
  }

  setConverting(true);

  const formData = new FormData();
  formData.append('file', selectedFile);
  formData.append('format', format);

  try {
    const response = await fetch('/convert', { method: 'POST', body: formData });

    if (!response.ok) {
      const text = await response.text();
      showError(text.trim() || "Something went wrong on our end — please try again.");
      setConverting(false);
      return;
    }

    // Trigger download.
    const blob = await response.blob();
    const cd = response.headers.get('Content-Disposition') || '';
    const match = cd.match(/filename="([^"]+)"/);
    const dlName = match ? match[1] : `converted.${format}`;

    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = dlName;
    document.body.appendChild(a);
    a.click();
    a.remove();
    URL.revokeObjectURL(url);

    resetUI();
  } catch (err) {
    showError("Something went wrong on our end — please try again.");
    setConverting(false);
  }
});

// === UI State Helpers ===

function setConverting(converting) {
  convertBtn.disabled = converting;
  spinner.classList.toggle('hidden', !converting);
  if (converting) hideError();
}

function showError(msg) {
  errorMsg.textContent = msg;
  errorMsg.classList.remove('hidden');
}

function hideError() {
  errorMsg.classList.add('hidden');
}

function resetUI() {
  selectedFile = null;
  fileInput.value = '';
  fileInfo.classList.add('hidden');
  formatRow.classList.add('hidden');
  convertBtn.classList.add('hidden');
  spinner.classList.add('hidden');
  dropZone.classList.remove('hidden');
  // Re-enable both radios so the next file gets a clean state.
  fmtPdf.disabled = false;
  fmtDocx.disabled = false;
  hideError();
  setConverting(false);
}
