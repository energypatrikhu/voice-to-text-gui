import type { KeyboardShortcut } from "#types/KeyboardShortcut.js";

export interface GameChatPrefixMapping {
  prefix: string;
  phrases: Array<string>;
}

export interface ConfigOptions {
  logs: {
    debug: boolean;
    saveToFile: boolean;
  };
  input: {
    holdToActivate: boolean;
    delay: number;
    keyboardShortcuts: Array<KeyboardShortcut>;
    autoRelease: {
      enabled: boolean;
      releaseTime: number;
    };
  };
  output: {
    textMode: "typed" | "pasted";
    typingDelay: number;
  };
  feedback: {
    sounds: {
      enabled: boolean;
      volume: number;
      mode: "default" | "custom";
      file: {
        filepath: string | null;
        basepath: string | null;
        basename: string | null;
      };
    };
    speech: {
      enabled: boolean;
      volume: number;
    };
    language: "hu" | "en";
  };
  speechRecognition: {
    customWordsAndPhrases: Array<string>;
  };
  replacers: {
    gameChatPrefixes: boolean;
    gameChatPrefixMappings: Array<GameChatPrefixMapping>;
  };
  windowAllowList: {
    enabled: boolean;
    windows: Array<string>;
  };
  macros: {
    enabled: boolean;
  };
  commands: {
    enabled: boolean;
    prefix: string;
    splitter: string;
  };
  update: {
    checkOnStartup: boolean;
    allowPrerelease: boolean;
    autoCheck: boolean;
    checkInterval: number;
  };
  others: {
    mtaConsoleInputMode: boolean;
    showActiveButtons: boolean;
    keyboardBackend: "winapi" | "interception";
  };
}
