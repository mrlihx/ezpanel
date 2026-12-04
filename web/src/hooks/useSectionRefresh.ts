import { useEffect, useRef } from 'react';

export function useSectionRefresh(
  section: string,
  refetch:
    ((options: { cancelRefetch: boolean }) => Promise<unknown>) | undefined,
) {
  const previous = useRef(section);
  useEffect(() => {
    if (previous.current === section) return;
    previous.current = section;
    void refetch?.({ cancelRefetch: false });
  }, [refetch, section]);
}
