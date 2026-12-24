/// <reference types="@sveltejs/kit" />
/// <reference types="svelte" />
/// <reference types="vite/client" />

declare interface Window {
  electron: {
    send: (channel: string, data: { event: string; data: any }) => void;
    sendSync: (channel: string, data: { event: string; data: any }) => void;
    receive: (
      channel: string,
      func: (data: { event: string; data: any }) => void,
    ) => void;
    getVersion: () => string;
  };
  audioPlayback: HTMLAudioElement;
}
