import Widgets from "./widgets.jsx";
export const dynamic = "force-dynamic"; // render on every request: a real server render, not a build-time snapshot
export default function Page() {
  return <main><h1>Next SSR host</h1><Widgets /></main>;
}
