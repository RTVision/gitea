import {userEvent} from 'vitest/browser';
import {initGlobalModal} from '../modules/modal.ts';
import {initImageViewer} from './image-viewer.ts';

beforeAll(() => {
  window.config.i18n = {preview: 'Preview', previous: 'Previous', next: 'Next'};
  initGlobalModal();
  initImageViewer();
});

test('navigate visible images across comments and attachment thumbnails', async () => {
  document.body.innerHTML = `
    <div class="comment-list">
      <div class="markup">
        <a class="image-link" href="/src/first"><img src="/media/first" alt="First"></a>
        <a href="/docs" target="_blank"><img src="/badge"></a>
        <a class="image-link" href="/hidden" hidden><img src="/hidden"></a>
      </div>
      <div class="thumbnails"><a class="image-link" href="/second"><img src="/second" alt="Second"></a></div>
      <div class="markup"><a class="image-link" href="/third"><picture><img src="/third" alt="Third"></picture></a></div>
    </div>
    <div class="markup"><a class="image-link" href="/other"><img src="/other"></a></div>
  `;
  const link = document.querySelector<HTMLAnchorElement>('.thumbnails a')!;
  await userEvent.click(link.querySelector('img')!);
  const dialog = document.querySelector('dialog')!;
  expect(dialog.ariaModal).toBe('true');
  const preview = dialog.querySelector('img')!;
  expect(preview.alt).toBe('Second');
  expect(dialog.textContent).toContain('2 / 3');
  await userEvent.click(dialog.querySelector('[aria-label="Next"]')!);
  expect(preview.alt).toBe('Third');
  await userEvent.keyboard('{ArrowRight}');
  expect(preview.getAttribute('src')).toMatch(/\/media\/first$/);
  expect(dialog.querySelector('a')!.pathname).toBe('/src/first');
  await userEvent.keyboard('{ArrowLeft}');
  expect(preview.alt).toBe('Third');
  await userEvent.click(dialog.querySelector('[aria-label="Previous"]')!);
  expect(preview.alt).toBe('Second');
  await userEvent.keyboard('{Escape}');
  expect(dialog.isConnected).toBe(false);
  expect(document.activeElement).toBe(link);
});

test('a single image keeps modified clicks and opens from the keyboard without navigation', async () => {
  document.body.innerHTML = '<div class="markup"><a class="image-link" href="#original"><img src="/image" alt="Only image"></a></div>';
  const link = document.querySelector('a')!;
  link.dispatchEvent(new MouseEvent('click', {bubbles: true, cancelable: true, ctrlKey: true}));
  expect(document.querySelector('dialog')).toBeNull();
  link.focus();
  await userEvent.keyboard('{Enter}');
  const dialog = document.querySelector('dialog')!;
  expect(dialog.querySelector('img')!.alt).toBe('Only image');
  expect(dialog.querySelector('[aria-keyshortcuts]')).toBeNull();
  dialog.querySelector<HTMLButtonElement>('.close-modal')!.click();
});
