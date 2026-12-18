import { Metadata } from "next";

export const metadata: Metadata = { title: "Slipway example" };

export default function Home() {
  return (
    <main style={{ fontFamily: "system-ui", padding: 48 }}>
      <h1>It works.</h1>
      <p>This app was deployed with Slipway.</p>
    </main>
  );
}
