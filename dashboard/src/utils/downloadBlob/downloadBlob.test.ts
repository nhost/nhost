import { vi } from 'vitest';
import downloadBlob from './downloadBlob';

afterEach(() => {
  vi.useRealTimers();
  vi.restoreAllMocks();
});

it('uses only the filename and releases the download URL after the click', () => {
  vi.useFakeTimers();
  vi.spyOn(URL, 'createObjectURL').mockReturnValue('blob:download');
  const revoke = vi.spyOn(URL, 'revokeObjectURL').mockImplementation(() => {});
  const click = vi
    .spyOn(HTMLAnchorElement.prototype, 'click')
    .mockImplementation(() => {});

  downloadBlob(new Blob(['contents']), 'folder/subfolder/file.txt');

  expect(click.mock.contexts[0]).toMatchObject({
    download: 'file.txt',
    isConnected: false,
  });
  expect(revoke).not.toHaveBeenCalled();
  vi.runAllTimers();
  expect(revoke).toHaveBeenCalledExactlyOnceWith('blob:download');
});
