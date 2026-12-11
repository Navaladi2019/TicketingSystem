<script>
  import { getToken, baseUrl, record, requestId, entity } from "./common.js";
  // Svelte 5: `use:` actions set the JS property and `on:` the listeners on custom elements.
  const withToken = (node) => { node.getToken = getToken; };
</script>
<div>
  <nava-my-requests base-url={baseUrl} entity={entity} use:withToken onnava-open={(e) => record("opened", e.detail)}></nava-my-requests>
  <nava-raise base-url={baseUrl} entity={entity} use:withToken onnava-created={(e) => record("created", e.detail)}></nava-raise>
  <nava-request base-url={baseUrl} entity={entity} record-id={requestId} use:withToken onnava-commented={(e) => record("commented", e.detail)} onnava-transitioned={(e) => record("transitioned", e.detail)}></nava-request>
  <pre id="out"></pre>
</div>
