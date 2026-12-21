import {
  Ellipsis as DotsHorizontalIcon,
  Pencil as PencilIcon,
  PlusIcon,
  Trash2 as TrashIcon,
} from 'lucide-react';
import { useDialog } from '@/components/common/DialogProvider';
import { Button } from '@/components/ui/v3/button';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/v3/dropdown-menu';
import {
  Table,
  TableBody,
  TableCell,
  TableFooter,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/v3/table';
import { executeWithProjectToast } from '@/features/orgs/projects/common/utils/executeWithProjectToast';
import {
  isToRemoteSchemaRelationshipDefinition,
  isToSourceRelationshipDefinition,
} from '@/features/orgs/projects/database/dataGrid/types/relationships/guards';
import { useDeleteRemoteSchemaRelationshipMutation } from '@/features/orgs/projects/remote-schemas/hooks/useDeleteRemoteSchemaRelationshipMutation';
import type {
  RemoteSchemaInfoRemoteRelationshipsItem,
  RemoteSchemaInfoRemoteRelationshipsItemRelationshipsItem,
} from '@/utils/hasura-api/generated/schemas';
import RelationshipTableCell from './RelationshipTableCell';

export interface RemoteSchemaRelationshipsInfoTableProps {
  sourceRemoteSchema: string;
  remoteRelationships: RemoteSchemaInfoRemoteRelationshipsItem[];
  onSelectRelationship?: (
    relationship: RemoteSchemaInfoRemoteRelationshipsItemRelationshipsItem,
  ) => void;
  onDeleteRelationship?: () => void;
  onAddRelationship?: () => void;
}

// biome-ignore lint/complexity/noExcessiveLinesPerFunction: existing violation; split this function when you change it. Never add new suppressions for this rule.
export default function RemoteSchemaRelationshipsInfoTable({
  sourceRemoteSchema,
  remoteRelationships,
  onSelectRelationship,
  onDeleteRelationship,
  onAddRelationship,
}: RemoteSchemaRelationshipsInfoTableProps) {
  const { openAlertDialog } = useDialog();

  const getRelationshipType = (
    relationship: RemoteSchemaInfoRemoteRelationshipsItemRelationshipsItem,
  ) => {
    if (isToRemoteSchemaRelationshipDefinition(relationship.definition)) {
      return 'Remote Schema';
    }

    if (isToSourceRelationshipDefinition(relationship.definition)) {
      return relationship.definition.to_source.relationship_type;
    }

    return 'Unknown';
  };

  const getRelationshipTarget = (
    relationship: RemoteSchemaInfoRemoteRelationshipsItemRelationshipsItem,
  ) => {
    if (isToRemoteSchemaRelationshipDefinition(relationship.definition)) {
      return relationship.definition.to_remote_schema.remote_schema;
    }

    if (isToSourceRelationshipDefinition(relationship.definition)) {
      return relationship.definition.to_source.source;
    }

    return 'Unknown';
  };

  const { mutateAsync: deleteRemoteSchemaRelationship } =
    useDeleteRemoteSchemaRelationshipMutation();

  const handleDeleteRelationship = async (
    relationship: RemoteSchemaInfoRemoteRelationshipsItemRelationshipsItem,
    typeName: string,
  ) => {
    await executeWithProjectToast(
      async () => {
        await deleteRemoteSchemaRelationship({
          args: {
            name: relationship.name,
            remote_schema: sourceRemoteSchema,
            type_name: typeName,
          },
        });
        onDeleteRelationship?.();
      },
      {
        loadingMessage: 'Deleting relationship...',
        successMessage: 'Relationship deleted successfully.',
        errorMessage: 'Failed to delete relationship',
      },
    );
  };

  const handleDeleteRelationshipClick = (
    relationship: RemoteSchemaInfoRemoteRelationshipsItemRelationshipsItem,
    typeName: string,
  ) => {
    openAlertDialog({
      title: 'Delete Relationship',
      payload: (
        <span>
          Are you sure you want to delete the{' '}
          <strong className="break-all">{relationship.name}</strong>{' '}
          relationship?
        </span>
      ),
      props: {
        primaryButtonText: 'Delete',
        primaryButtonColor: 'error',
        onPrimaryAction: () => handleDeleteRelationship(relationship, typeName),
      },
    });
  };

  const handleEditRelationshipClick = (
    relationship: RemoteSchemaInfoRemoteRelationshipsItemRelationshipsItem,
  ) => {
    onSelectRelationship?.(relationship);
  };

  return (
    <div className="px-6">
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead className="w-[100px]">Name</TableHead>
            <TableHead>Target</TableHead>
            <TableHead>Type</TableHead>
            <TableHead>Relationship</TableHead>
            <TableHead>Action</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {remoteRelationships?.map((remoteRelationship) =>
            remoteRelationship.relationships.map((relationship) => (
              <TableRow key={relationship.name}>
                <TableCell className="font-medium">
                  {relationship.name}
                </TableCell>
                <TableCell>{getRelationshipTarget(relationship)}</TableCell>
                <TableCell>{getRelationshipType(relationship)}</TableCell>
                <TableCell>
                  <RelationshipTableCell relationship={relationship} />
                </TableCell>
                <TableCell>
                  <DropdownMenu>
                    <DropdownMenuTrigger asChild>
                      <Button type="button" variant="subtle" size="icon">
                        <DotsHorizontalIcon />
                      </Button>
                    </DropdownMenuTrigger>
                    <DropdownMenuContent align="end" className="w-52">
                      <DropdownMenuItem
                        className="cursor-pointer gap-2"
                        onClick={() =>
                          handleEditRelationshipClick(relationship)
                        }
                      >
                        <PencilIcon className="h-4 w-4 text-muted-foreground" />
                        <span>Edit Relationship</span>
                      </DropdownMenuItem>
                      <DropdownMenuItem
                        className="cursor-pointer gap-2 text-destructive focus:bg-destructive-hover focus:text-destructive"
                        onClick={() =>
                          handleDeleteRelationshipClick(
                            relationship,
                            remoteRelationship.type_name,
                          )
                        }
                      >
                        <TrashIcon className="h-4 w-4" />
                        <span>Delete Relationship</span>
                      </DropdownMenuItem>
                    </DropdownMenuContent>
                  </DropdownMenu>
                </TableCell>
              </TableRow>
            )),
          )}
        </TableBody>
        <TableFooter>
          <TableRow>
            <TableCell colSpan={5} className="px-0 py-2">
              <Button
                variant="link"
                className="hover:no-underline"
                color="secondary"
                onClick={onAddRelationship}
              >
                <PlusIcon />
                Add Relationship
              </Button>
            </TableCell>
          </TableRow>
        </TableFooter>
      </Table>
    </div>
  );
}
