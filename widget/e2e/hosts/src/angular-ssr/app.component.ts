import { Component, CUSTOM_ELEMENTS_SCHEMA } from "@angular/core";
// Executed on the server during renderApplication: the import runs the module under Angular's DOM shim.
import "@nava/records-widget/v2";

@Component({
  selector: "app-root",
  standalone: true,
  schemas: [CUSTOM_ELEMENTS_SCHEMA],
  template: `<main><h1>Angular SSR host</h1><nava-my-requests base-url="https://api.test" entity="ticket"></nava-my-requests><nava-raise base-url="https://api.test" entity="ticket"></nava-raise></main>`,
})
export class AppComponent {}
