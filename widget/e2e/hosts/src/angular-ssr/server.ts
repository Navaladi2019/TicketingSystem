import "zone.js"; // the default (zone-based) setup, as a standard Angular SSR app runs
import { bootstrapApplication } from "@angular/platform-browser";
import type { BootstrapContext } from "@angular/platform-browser";
import { provideServerRendering, renderApplication } from "@angular/platform-server";
import { AppComponent } from "./app.component";

const html = await renderApplication((context: BootstrapContext) => bootstrapApplication(AppComponent, { providers: [provideServerRendering()] }, context), {
  document: "<!doctype html><html><head></head><body><app-root></app-root></body></html>",
});
process.stdout.write(html);
