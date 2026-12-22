const HIGHLIGHT_MS = 1500;
const timeouts = new Map<string, ReturnType<typeof setTimeout>>();

export default function highlightSection(id: string) {
  const section = document.getElementById(id);
  if (!section) {
    return;
  }

  section.scrollIntoView({ block: 'start' });
  section.setAttribute('data-highlighted', 'true');

  clearTimeout(timeouts.get(id));
  timeouts.set(
    id,
    setTimeout(() => {
      section.removeAttribute('data-highlighted');
      timeouts.delete(id);
    }, HIGHLIGHT_MS),
  );
}
