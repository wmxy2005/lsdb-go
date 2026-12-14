declare module 'xgplayer' {
  interface PlayerOptions {
    el: HTMLElement;
    url?: string;
    poster?: string;
    fluid?: boolean;
    volume?: number;
    fullscreen?: {
      useCssFullscreen?: boolean;
      target?: HTMLElement | null;
    };
    cssFullscreen?: {
      target?: HTMLElement | null;
      disable?: boolean;
    };
    [key: string]: unknown;
  }

  interface PluginOptions {
    player: Player;
    pluginName: string;
    config: Record<string, unknown>;
    root?: HTMLElement;
    index?: number;
  }

  export class Plugin {
    static get pluginName(): string;
    static get defaultConfig(): Record<string, unknown>;
    static POSITIONS: { CONTROLS_LEFT: string };
    config: Record<string, unknown>;
    root: HTMLElement | null;
    constructor(options: PluginOptions);
    render(): string | HTMLElement;
    afterCreate(): void;
    destroy(): void;
  }

  export default class Player {
    config: PlayerOptions;
    src: string;
    currentTime: number;
    play(): Promise<void> | void;
    switchURL(url: string): Promise<unknown> | null;
    registerPlugin<T extends Plugin>(plugin: new (options: PluginOptions) => T, options?: Record<string, unknown>): T | undefined;
    constructor(options: PlayerOptions);
    on(event: string, handler: (...args: unknown[]) => void): void;
    off(event: string, handler: (...args: unknown[]) => void): void;
    pause(): void;
    exitCssFullscreen(): void;
    destroy(): void;
  }
}

declare module 'xgplayer/dist/index.min.css';
