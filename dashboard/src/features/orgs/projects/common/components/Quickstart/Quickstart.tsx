import type { PropsWithChildren } from 'react';

export function Quickstart({ children }: PropsWithChildren) {
  return (
    <div className="mx-auto w-full max-w-[1000px] space-y-6 px-4 pt-6 pb-20 md:px-8 lg:space-y-7 lg:pt-9 [@media(max-height:780px)]:space-y-5 [@media(max-height:780px)]:pt-5">
      {children}
    </div>
  );
}
