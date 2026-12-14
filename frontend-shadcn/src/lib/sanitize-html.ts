const ALLOWED_TAGS = new Set([
  'a', 'abbr', 'b', 'blockquote', 'br', 'code', 'dd', 'del', 'div', 'dl', 'dt',
  'em', 'h1', 'h2', 'h3', 'h4', 'h5', 'h6', 'hr', 'i', 'img', 'ins', 'kbd',
  'li', 'mark', 'ol', 'p', 'pre', 'q', 's', 'small', 'span', 'strong', 'sub',
  'sup', 'table', 'tbody', 'td', 'tfoot', 'th', 'thead', 'tr', 'u', 'ul',
]);

const DROP_WITH_CONTENT_TAGS = new Set([
  'script', 'style', 'iframe', 'object', 'embed', 'form', 'input', 'button',
  'textarea', 'select', 'svg', 'math', 'template', 'noscript',
]);

const ALLOWED_ATTRS: Record<string, Set<string>> = {
  '*': new Set(['title', 'lang', 'dir']),
  a: new Set(['href', 'target', 'rel']),
  img: new Set(['src', 'alt', 'width', 'height', 'loading']),
  td: new Set(['colspan', 'rowspan']),
  th: new Set(['colspan', 'rowspan', 'scope']),
};

function isSafeUrl(value: string, allowDataImage: boolean): boolean {
  const trimmed = value.trim();
  if (!trimmed) return true;
  if (trimmed.startsWith('#') || trimmed.startsWith('/') || trimmed.startsWith('./') || trimmed.startsWith('../')) {
    return !trimmed.startsWith('//');
  }
  const normalized = trimmed.replace(/[\u0000-\u0020]+/g, '').toLowerCase();
  if (normalized.startsWith('http:') || normalized.startsWith('https:') || normalized.startsWith('mailto:')) {
    return true;
  }
  if (allowDataImage && /^data:image\/(png|jpeg|jpg|gif|webp);base64,/.test(normalized)) {
    return true;
  }
  return false;
}

function sanitizeElement(node: Element) {
  for (const child of Array.from(node.childNodes)) {
    if (child.nodeType === Node.COMMENT_NODE) {
      child.remove();
      continue;
    }
    if (child.nodeType !== Node.ELEMENT_NODE) continue;

    const el = child as Element;
    const tag = el.tagName.toLowerCase();

    if (DROP_WITH_CONTENT_TAGS.has(tag)) {
      el.remove();
      continue;
    }

    sanitizeElement(el);

    if (!ALLOWED_TAGS.has(tag)) {
      // Unwrap disallowed formatting tags while keeping their sanitized children.
      el.replaceWith(...Array.from(el.childNodes));
      continue;
    }

    const globalAllowed = ALLOWED_ATTRS['*'];
    const tagAllowed = ALLOWED_ATTRS[tag];
    for (const attr of Array.from(el.attributes)) {
      const name = attr.name.toLowerCase();
      if (!globalAllowed.has(name) && !tagAllowed?.has(name)) {
        el.removeAttribute(attr.name);
        continue;
      }
      if (name === 'href' && !isSafeUrl(attr.value, false)) {
        el.removeAttribute(attr.name);
      } else if (name === 'src' && !isSafeUrl(attr.value, true)) {
        el.removeAttribute(attr.name);
      }
    }

    if (tag === 'a' && el.getAttribute('target') === '_blank') {
      el.setAttribute('rel', 'noopener noreferrer');
    }
  }
}

export function sanitizeHtml(html: string): string {
  if (!html || typeof DOMParser === 'undefined') return '';
  const doc = new DOMParser().parseFromString(html, 'text/html');
  sanitizeElement(doc.body);
  return doc.body.innerHTML;
}
