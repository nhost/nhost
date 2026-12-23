import { render, screen } from '@/tests/testUtils';
import { CodeEditor } from './code-editor';

it('labels the editable textbox rather than its wrapper', async () => {
  render(<CodeEditor aria-label="SQL editor" value="SELECT 1" />);

  const editor = await screen.findByRole('textbox', { name: 'SQL editor' });
  expect(editor).toHaveAttribute('contenteditable', 'true');
  expect(screen.getByLabelText('SQL editor')).toBe(editor);
});
