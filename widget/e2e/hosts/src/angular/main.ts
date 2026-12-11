import "zone.js";
import { Component, CUSTOM_ELEMENTS_SCHEMA, ElementRef, AfterViewInit, ViewChild } from "@angular/core";
import { bootstrapApplication } from "@angular/platform-browser";
import { getToken, baseUrl, record, requestId, entity } from "../common.js";

// AOT-compiled with ngc (JIT needs `new Function`, which `script-src 'self'` forbids). CUSTOM_ELEMENTS_SCHEMA allows the tags and `[getToken]` property binding.
@Component({
  selector: "app-root",
  standalone: true,
  schemas: [CUSTOM_ELEMENTS_SCHEMA],
  template: `
    <div>
      <nava-my-requests [attr.base-url]="baseUrl" [attr.entity]="entity" [getToken]="getToken" (nava-open)="opened($event)"></nava-my-requests>
      <nava-raise [attr.base-url]="baseUrl" [attr.entity]="entity" [getToken]="getToken" (nava-created)="created($event)"></nava-raise>
      <nava-request [attr.base-url]="baseUrl" [attr.entity]="entity" [attr.record-id]="requestId" [getToken]="getToken" (nava-commented)="commented($event)" (nava-transitioned)="transitioned($event)"></nava-request>
      <pre id="out"></pre>
    </div>`,
})
export class AppComponent {
  baseUrl = baseUrl;
  getToken = getToken;
  requestId = requestId;
  entity = entity;
  opened(e: Event) { record("opened", (e as CustomEvent).detail); }
  commented(e: Event) { record("commented", (e as CustomEvent).detail); }
  transitioned(e: Event) { record("transitioned", (e as CustomEvent).detail); }
  created(e: Event) { record("created", (e as CustomEvent).detail); }
}
bootstrapApplication(AppComponent).catch((e) => console.error(e));
