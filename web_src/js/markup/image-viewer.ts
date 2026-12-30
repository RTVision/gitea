import {showModal} from '../modules/modal.ts';
import {svgRaw} from '../svg.ts';
import {addDelegatedEventListener, createElementFromHTML, isElemVisible, isPlainClick} from '../utils/dom.ts';
import {html} from '../utils/html.ts';

export function initImageViewer() {
  addDelegatedEventListener(document, 'click', 'a.image-link', (link: HTMLAnchorElement, e: MouseEvent) => {
    if (e.defaultPrevented || !isPlainClick(e)) return;

    const container = link.closest('.comment-list') ?? link.closest('.markup, .thumbnails');
    if (!container) return;
    const images = Array.from(container.querySelectorAll<HTMLImageElement>('a.image-link img')).filter(isElemVisible);
    const index = images.findIndex((image) => link.contains(image));
    if (index === -1) return;

    e.preventDefault();
    showImageViewer(images, index);
  });
}

function showImageViewer(images: HTMLImageElement[], index: number) {
  const {i18n} = window.config;
  const dialog = createElementFromHTML<HTMLDialogElement>(html`
    <dialog class="modal-dialog image-viewer" aria-modal="true" aria-label="${i18n.preview}">
      <div class="flex-text-block tw-relative tw-h-14 tw-pl-4 tw-pr-12">
        <span aria-live="polite" class="tw-shrink-0 tw-tabular-nums"></span>
        <a class="tw-truncate" target="_blank" rel="noopener noreferrer"></a>
        <button type="button" class="close-modal"></button>
      </div>
      <div class="tw-flex tw-items-center">
        <button type="button" class="btn interact-bg tw-shrink-0 tw-rounded-full tw-p-3" aria-label="${i18n.previous}" aria-keyshortcuts="ArrowLeft">${svgRaw('octicon-chevron-left', 24)}</button>
        <img class="tw-min-w-0 tw-flex-1 tw-object-contain">
        <button type="button" class="btn interact-bg tw-shrink-0 tw-rounded-full tw-p-3" aria-label="${i18n.next}" aria-keyshortcuts="ArrowRight">${svgRaw('octicon-chevron-right', 24)}</button>
      </div>
    </dialog>
  `);
  const preview = dialog.querySelector('img')!;
  const original = dialog.querySelector('a')!;
  const counter = dialog.querySelector('span')!;
  const previous = dialog.querySelector('[aria-keyshortcuts="ArrowLeft"]')!;
  const next = dialog.querySelector('[aria-keyshortcuts="ArrowRight"]')!;

  function display(offset: number) {
    index = (index + offset + images.length) % images.length;
    const image = images[index];
    preview.src = image.currentSrc || image.src;
    preview.alt = image.alt;
    original.href = image.closest('a')!.href;
    original.textContent = image.alt || image.title || i18n.preview;
    counter.textContent = `${index + 1} / ${images.length}`;
  }

  if (images.length > 1) {
    previous.addEventListener('click', () => display(-1));
    next.addEventListener('click', () => display(1));
    dialog.addEventListener('keydown', (e) => {
      if (e.altKey || e.ctrlKey || e.metaKey || e.shiftKey) return;
      if (e.key !== 'ArrowLeft' && e.key !== 'ArrowRight') return;
      e.preventDefault();
      display(e.key === 'ArrowLeft' ? -1 : 1);
    });
  } else {
    previous.remove();
    next.remove();
    counter.remove();
  }
  display(0);
  showModal(dialog);
}
