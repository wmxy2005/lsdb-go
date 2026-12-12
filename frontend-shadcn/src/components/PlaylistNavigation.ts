import { Plugin } from "xgplayer";

interface NavigationState {
  count: number;
  index: number;
  previousLabel: string;
  nextLabel: string;
}

// Keep both controls inside xgplayer so they remain available in fullscreen.
export class PlaylistNavigation extends Plugin {
  static get pluginName() { return "playlistNavigation"; }
  static get defaultConfig() {
    return { position: Plugin.POSITIONS.CONTROLS_LEFT, index: 1 };
  }

  private previousButton: HTMLButtonElement | null = null;
  private nextButton: HTMLButtonElement | null = null;

  render(): HTMLElement {
    const root = document.createElement("div");
    root.className = "item-video-navigation";
    root.hidden = true;
    for (const direction of ["previous", "next"] as const) {
      const button = document.createElement("button");
      button.type = "button";
      button.className = `item-video-${direction}`;
      button.dataset.videoStep = direction;
      button.disabled = true;
      const shape = direction === "previous"
        ? '<path d="M19 20 9 12 19 4Z"/><path d="M5 4v16"/>'
        : '<path d="m5 4 10 8-10 8Z"/><path d="M19 4v16"/>';
      button.innerHTML = `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">${shape}</svg>`;
      root.appendChild(button);
    }
    return root;
  }

  afterCreate() {
    this.previousButton = this.root?.querySelector(".item-video-previous") ?? null;
    this.nextButton = this.root?.querySelector(".item-video-next") ?? null;
    this.root?.addEventListener("click", this.onClick);
    this.root?.addEventListener("keydown", this.onKeyDown);
  }

  update(state: NavigationState) {
    if (!this.root || !this.previousButton || !this.nextButton) return;
    this.root.hidden = state.count <= 1;
    this.previousButton.disabled = state.index <= 0;
    this.nextButton.disabled = state.index < 0 || state.index >= state.count - 1;
    this.previousButton.title = state.previousLabel;
    this.previousButton.setAttribute("aria-label", state.previousLabel);
    this.nextButton.title = state.nextLabel;
    this.nextButton.setAttribute("aria-label", state.nextLabel);
  }

  private onClick = (event: MouseEvent) => {
    const button = event.target instanceof Element
      ? event.target.closest<HTMLButtonElement>("button[data-video-step]") : null;
    if (!button || !this.root?.contains(button) || button.disabled) return;
    event.preventDefault();
    event.stopPropagation();
    const action = button.dataset.videoStep === "previous" ? this.config.onPrevious : this.config.onNext;
    if (typeof action === "function") action();
  };

  private onKeyDown = (event: KeyboardEvent) => {
    // Native buttons handle Enter/Space; prevent xgplayer's keyboard handler
    // from also toggling playback for the same key press.
    if (event.key === "Enter" || event.key === " ") event.stopPropagation();
  };

  destroy() {
    this.root?.removeEventListener("click", this.onClick);
    this.root?.removeEventListener("keydown", this.onKeyDown);
    this.previousButton = null;
    this.nextButton = null;
    super.destroy();
  }
}
