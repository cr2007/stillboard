// A minimal page: it shows the status as JSON. The frame PNG shows as its length only.
import { Service, events, type Status } from "./mygo";

const out = document.querySelector<HTMLPreElement>("#status")!;

function show(s: Status) {
  const frame = { ...s.Frame, PNG: `${s.Frame.PNG.length} characters` };
  out.textContent = JSON.stringify({ ...s, Frame: frame }, null, 2);
}

events.status.on(show);
show(await Service.status());
