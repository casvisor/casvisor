// Copyright 2024 The casbin Authors. All Rights Reserved.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//      http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

import type {Session} from "@/backend/types";
import {keepCredentialsInTab} from "@/components/access/ConnectButton";

export function debounce<T extends (...args: any[]) => void>(fn: T, delay = 500) {
  let timer: ReturnType<typeof setTimeout> | null = null;
  return (...args: Parameters<T>) => {
    if (timer) {
      clearTimeout(timer);
    }
    timer = setTimeout(() => {
      timer = null;
      fn(...args);
    }, delay);
  };
}

type KeyboardLock = {lock: (codes?: string[]) => Promise<void>; unlock: () => void};

function keyboardLock(): KeyboardLock | undefined {
  return (navigator as Navigator & {keyboard?: KeyboardLock}).keyboard;
}

if (typeof document !== "undefined") {
  document.addEventListener("fullscreenchange", () => {
    if (!document.fullscreenElement) {
      keyboardLock()?.unlock();
    }
  });
}

/** In fullscreen, Chrome and Edge also hand the page the keys the system
 *  would take, such as Alt+Tab, the Windows key and Esc, so they reach the
 *  remote host. Holding Esc, or Ctrl+Alt+Shift+F, leaves fullscreen. */
export function toggleFullscreen() {
  if (document.fullscreenElement) {
    document.exitFullscreen?.();
  } else {
    document.documentElement.requestFullscreen?.()
      .then(() => keyboardLock()?.lock())
      .catch(() => undefined);
  }
}

/** The props every connection view takes, whether it fills the window or a workbench tab. */
export interface ConnectionProps {
  assetId: string;
  /** set inside the workbench, where the view shares the window with the tab bar */
  inTab?: boolean;
  username?: string;
  password?: string;
  /** the account of the asset to connect as, the asset's own account when empty */
  account?: string;
  /** lets the workbench close the connection when its tab is closed */
  addClient?: (client: {disconnect: () => void}) => void;
  /** closes the workbench tab, or the window when the view has it to itself */
  onClose?: () => void;
  /** tells the session the view has started, for the watermark over it */
  onSession?: (session: Session) => void;
}

/** Holds a Web Lock until the returned function is called. Chrome freezes a
 *  page that has been in the background for a while, which closes its
 *  WebSockets, but it does not freeze a page holding a lock. */
export function holdPageLock(): () => void {
  let released = false;
  let release = () => {
    released = true;
  };
  navigator.locks?.request(`casvisor-connection-${Math.random()}`, () => {
    if (released) {
      return undefined;
    }
    return new Promise<void>((resolve) => {
      release = resolve;
    });
  }).catch(() => undefined);
  return () => release();
}

const entryScript = /\/static\/index-[\w-]+\.js/;

/** Reloads a connection page when the server has a newer frontend than the
 *  one it runs, which happens when the server is upgraded while the page stays
 *  open, and resolves whether it did. The credentials typed for the connection
 *  are handed to the reloaded page. The workbench is left alone, as reloading
 *  it would close its other tabs. */
export async function reloadIfUpdated(props: ConnectionProps): Promise<boolean> {
  if (props.inTab) {
    return false;
  }
  const current = Array.from(document.scripts).map((s) => s.getAttribute("src") ?? "").find((src) => entryScript.test(src));
  if (!current) {
    return false;
  }
  try {
    const res = await fetch("/", {cache: "no-store"});
    const latest = res.ok ? (await res.text()).match(entryScript)?.[0] : undefined;
    if (!latest || current.endsWith(latest)) {
      return false;
    }
  } catch {
    return false;
  }
  if (props.username || props.password) {
    keepCredentialsInTab(props.assetId, props.username ?? "", props.password ?? "");
  }
  window.location.reload();
  return true;
}

export function closeView(props: ConnectionProps) {
  if (props.onClose) {
    props.onClose();
  } else {
    window.close();
  }
}

/** Key combinations a browser cannot send itself, as X11 keysyms. */
export const HotKeys: {label: string; keys: number[]}[] = [
  {label: "Ctrl+Alt+Delete", keys: [0xffe3, 0xffe9, 0xffff]},
  {label: "Ctrl+Alt+Backspace", keys: [0xffe3, 0xffe9, 0xff08]},
  {label: "Windows+D", keys: [0xffeb, 0x64]},
  {label: "Windows+E", keys: [0xffeb, 0x65]},
  {label: "Windows+R", keys: [0xffeb, 0x72]},
  {label: "Windows+X", keys: [0xffeb, 0x78]},
  {label: "Windows", keys: [0xffeb]},
];
