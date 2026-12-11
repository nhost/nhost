export interface RegionOption {
  id: string;
  city: string;
  country: string;
  code: string;
  disabled: boolean;
}

export interface RegionSelectorProps {
  regions: RegionOption[];
  selectedId: string;
  hoveredId: string | null;
  onSelect: (id: string) => void;
  onHover: (id: string | null) => void;
  disabled?: boolean;
}
