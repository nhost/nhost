import { act, render, screen } from '@testing-library/react-native';
import { Dimensions, Text } from 'react-native';
import { useLargeText } from '@/lib/useLargeText';

function LargeText() {
  return <Text testID="large">{String(useLargeText())}</Text>;
}

const initial = Dimensions.get('window');

function setFontScale(fontScale: number): void {
  const window = { ...initial, fontScale };
  Dimensions.set({ window, screen: window });
}

afterEach(async () => {
  await act(async () => setFontScale(initial.fontScale));
});

describe('useLargeText', () => {
  it('is off up to the largest standard text size', async () => {
    setFontScale(1.353);
    await render(<LargeText />);

    expect(screen.getByTestId('large')).toHaveTextContent('false');
  });

  it('is on from the first accessibility size', async () => {
    setFontScale(1.786);
    await render(<LargeText />);

    expect(screen.getByTestId('large')).toHaveTextContent('true');
  });

  it('follows the text size as it changes', async () => {
    setFontScale(1);
    await render(<LargeText />);

    await act(async () => setFontScale(2));

    expect(screen.getByTestId('large')).toHaveTextContent('true');
  });
});
