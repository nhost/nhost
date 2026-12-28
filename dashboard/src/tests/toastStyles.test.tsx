import { removeToast, showSuccessToast } from '@/utils/toast';
import { mockMatchMediaValue } from './mocks';
import { act, render, screen } from './testUtils';

afterEach(() => {
  act(() => removeToast());
  vi.unstubAllGlobals();
});

it('reuses one Goober stylesheet across toast renders', () => {
  vi.stubGlobal('matchMedia', mockMatchMediaValue);
  render(<div />);

  for (const message of ['First save', 'Second save']) {
    act(() => {
      showSuccessToast(message);
    });
    expect(screen.getByText(message)).toBeInTheDocument();
  }

  expect(document.head.querySelectorAll('style#_goober')).toHaveLength(1);
});
