// herdrkeys spike: answers three questions before herdrkeys moves to the app.
//
//   1. Does the mod start with the app, or only once shown?   -> starts[] in the dump
//   2. Can an outside process reach it?                       -> commands[] / inbox[]
//        a. `herdr-app do herdrkeys-spike.<name>` -> nextCommand()
//        b. a file dropped in data/herdrkeys-spike/inbox/ -> watchFolder()
//   3. Is a project (space/tab) colour visible to a mod?      -> agents/spaces/terminals
//
// Everything it learns goes to data/herdrkeys-spike/state.json under the app home,
// rewritten whenever it changes. Throwaway: delete the folder when done.

import { View, div } from "gpui-kit";
import { h_flex } from "gpui-base";
import { agents, spaces, panes, terminals, focused, appHome, checking, nextCommand, watchFolder, theme } from "herdr";
import * as fs from "fs/promises";

const DIR = `${appHome()}/data/herdrkeys-spike`;
const INBOX = `${DIR}/inbox`;
const STATE = `${DIR}/state.json`;

export default class Spike extends View {
  init(_props, cx) {
    this.commands = [];
    this.inbox = [];
    this.last = "";
    this.started = new Date().toISOString();
    if (checking()) return;

    cx.spawn(async (cx) => {
      await fs.mkdir(INBOX, { recursive: true });
      // Keep a history of starts across app launches, to compare with app launch times.
      let starts = [];
      try { starts = JSON.parse(await fs.readFile(STATE, "utf8")).starts ?? []; } catch {}
      this.starts = [...starts, this.started].slice(-20);
      this.dump();
      cx.notify();
    });

    // 2a: app commands addressed to this mod.
    cx.spawn(async (cx) => {
      for (;;) {
        const c = await nextCommand();
        this.commands = [...this.commands, { at: new Date().toISOString(), command: c }].slice(-20);
        this.dump();
        cx.notify();
      }
    });

    // 2b: files dropped by the daemon.
    cx.spawn(async (cx) => {
      await fs.mkdir(INBOX, { recursive: true });
      for (;;) {
        await watchFolder(INBOX);
        for (const name of await fs.readdir(INBOX)) {
          const path = `${INBOX}/${name}`;
          let body = null;
          try { body = await fs.readFile(path, "utf8"); await fs.rm(path); } catch {}
          this.inbox = [...this.inbox, { at: new Date().toISOString(), name, body }].slice(-20);
        }
        this.dump();
        cx.notify();
      }
    });

    // 3: agent state changes; rewrite the dump only when something moved.
    cx.timer.every(500, (cx) => { if (this.dump()) cx.notify(); });
  }

  dump() {
    if (!this.starts) return false;
    const state = {
      started: this.started,
      starts: this.starts,
      commands: this.commands,
      inbox: this.inbox,
      focused: focused(),
      agents: agents(),
      spaces: spaces(),
      panes: panes(),
      terminals: terminals(),
    };
    const text = JSON.stringify(state, null, 2);
    if (text === this.last) return false;
    this.last = text;
    fs.writeFile(STATE, text).catch((e) => console.log(`herdrkeys-spike: ${e}`));
    return true;
  }

  render() {
    const t = theme();
    const counts = {};
    for (const a of agents()) counts[a.status] = (counts[a.status] ?? 0) + 1;
    const summary = Object.entries(counts).map(([s, n]) => `${n} ${s}`).join(", ") || "no agents";
    const lastCmd = this.commands.at(-1)?.command ?? "none";
    const lastDrop = this.inbox.at(-1)?.name ?? "none";
    return h_flex()
      .size_full()
      .px(10)
      .gap(16)
      .items_center()
      .bg(t.surface)
      .text_size(12)
      .text_color(t.muted)
      .child(div().child(`herdrkeys spike · ${summary}`))
      .child(div().child(`command: ${lastCmd}`))
      .child(div().child(`inbox: ${lastDrop}`));
  }
}
