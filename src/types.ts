export const modules = ['orders', 'quotes', 'clients', 'users', 'sites', 'equipment'] as const;
export type ModuleName = (typeof modules)[number];
export const exportFormats = ['json', 'csv', 'xlsx'] as const;
export type ExportFormat = (typeof exportFormats)[number];

export interface EndpointDefinition {
  module: ModuleName;
  method: 'GET' | 'POST';
  path: string;
  dataPath?: string;
  pagination?: {
    pageParam: string;
    pageSizeParam: string;
    pageSize: number;
    totalPath?: string;
  };
  defaultParams?: Record<string, string>;
}
