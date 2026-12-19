import { useQuery } from '@tanstack/react-query';
import { fetchCategories } from '../api/categories';

export function useCategories() {
  return useQuery({
    queryKey: ['categories'],
    queryFn: ({ signal }) => fetchCategories(signal),
    staleTime: 60_000,
  });
}
