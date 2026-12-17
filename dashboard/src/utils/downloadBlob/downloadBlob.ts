export default function downloadBlob(blob: Blob, filename: string): void {
  // Downloads always use an inert MIME type, including files that support image previews.
  const url = URL.createObjectURL(
    new Blob([blob], { type: 'application/octet-stream' }),
  );
  const link = document.createElement('a');
  link.href = url;
  link.download = filename.split(/[\\/]/).pop() || 'attachment';
  document.body.append(link);
  link.click();
  link.remove();
  // Safari may not have started consuming the blob when click() returns.
  window.setTimeout(() => URL.revokeObjectURL(url), 1000);
}
