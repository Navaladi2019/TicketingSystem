"use client";
// A client component is still rendered on the server by Next.js: importing the module here runs it in the server render.
import "@nava/records-widget/v2";

export default function Widgets() {
  return (
    <div>
      <nava-my-requests base-url="https://api.test" entity="ticket"></nava-my-requests>
      <nava-raise base-url="https://api.test" entity="ticket"></nava-raise>
    </div>
  );
}
