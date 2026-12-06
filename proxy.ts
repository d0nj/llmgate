import { NextResponse } from "next/server";
import type { NextRequest } from "next/server";

const prefix = "/v1/models/";

export function proxy(request: NextRequest) {
  const { pathname } = request.nextUrl;

  if (!pathname.startsWith(prefix)) {
    return NextResponse.next();
  }

  const url = request.nextUrl.clone();
  url.pathname = "/v1/models";
  url.search = "";
  url.searchParams.set("id", pathname.slice(prefix.length));

  return NextResponse.rewrite(url);
}

export const config = {
  matcher: ["/v1/models/:path*"],
};
