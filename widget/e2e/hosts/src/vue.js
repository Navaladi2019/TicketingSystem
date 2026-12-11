import { createApp, h, ref, onMounted } from "vue";
import { getToken, baseUrl, record, requestId } from "./common.js";

// Vue 3 runtime build (render functions: no template compiler, no eval). `isCustomElement` marks the tags; `.getToken` binds the property, `onNava-open` the event.
const App = {
  setup() {
    const out = ref("");
    onMounted(() => { out.value = ""; });
    return () =>
      h("div", null, [
        h("nava-my-requests", { "base-url": baseUrl, entity: "loan_application", ".getToken": getToken, "onNava-open": (e) => record("opened", e.detail) }),
        h("nava-raise", { "base-url": baseUrl, entity: "loan_application", ".getToken": getToken, "onNava-created": (e) => record("created", e.detail) }),
        h("nava-request", { "base-url": baseUrl, entity: "loan_application", "record-id": requestId, ".getToken": getToken, "onNava-commented": (e) => record("commented", e.detail), "onNava-transitioned": (e) => record("transitioned", e.detail) }),
        h("pre", { id: "out" }, out.value),
      ]);
  },
};
const app = createApp(App);
app.config.compilerOptions.isCustomElement = (tag) => tag.startsWith("nava-");
app.mount("#app");
