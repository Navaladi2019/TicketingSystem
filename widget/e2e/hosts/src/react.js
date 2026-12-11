import { createElement as h, useEffect, useRef } from "react";
import { createRoot } from "react-dom/client";
import { getToken, baseUrl, record, requestId } from "./common.js";

// React 19 passes unknown props on custom elements as properties when the element defines them (getToken) and as attributes otherwise;
// events are wired with addEventListener in an effect, the documented way for custom events.
function Widget({ tag, entity, onEvent, attrs = {} }) {
  const ref = useRef(null);
  useEffect(() => {
    const el = ref.current;
    el.getToken = getToken;
    const handlers = Object.entries(onEvent).map(([name, fn]) => [name, (e) => fn(e.detail)]);
    for (const [name, fn] of handlers) el.addEventListener(name, fn);
    return () => handlers.forEach(([name, fn]) => el.removeEventListener(name, fn));
  }, []);
  return h(tag, { ref, "base-url": baseUrl, entity, ...attrs });
}
createRoot(document.getElementById("app")).render(
  h("div", null,
    h(Widget, { tag: "nava-my-requests", entity: "loan_application", onEvent: { "nava-open": (d) => record("opened", d) } }),
    h(Widget, { tag: "nava-raise", entity: "loan_application", onEvent: { "nava-created": (d) => record("created", d) } }),
    h(Widget, { tag: "nava-request", entity: "loan_application", attrs: { "record-id": requestId }, onEvent: { "nava-commented": (d) => record("commented", d), "nava-transitioned": (d) => record("transitioned", d) } }),
    h("pre", { id: "out" })),
);
