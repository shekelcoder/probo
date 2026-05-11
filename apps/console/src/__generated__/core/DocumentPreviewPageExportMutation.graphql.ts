/**
 * @generated SignedSource<<29ba2be1ffaa76afc41b59562fad64ee>>
 * @lightSyntaxTransform
 * @nogrep
 */

/* tslint:disable */
/* eslint-disable */
// @ts-nocheck

import { ConcreteRequest } from 'relay-runtime';
export type ExportDocumentVersionPDFInput = {
  documentVersionId: string;
  watermarkEmail?: string | null | undefined;
  withSignatures: boolean;
  withWatermark: boolean;
};
export type DocumentPreviewPageExportMutation$variables = {
  input: ExportDocumentVersionPDFInput;
};
export type DocumentPreviewPageExportMutation$data = {
  readonly exportDocumentVersionPDF: {
    readonly data: string;
  };
};
export type DocumentPreviewPageExportMutation = {
  response: DocumentPreviewPageExportMutation$data;
  variables: DocumentPreviewPageExportMutation$variables;
};

const node: ConcreteRequest = (function(){
var v0 = [
  {
    "defaultValue": null,
    "kind": "LocalArgument",
    "name": "input"
  }
],
v1 = [
  {
    "alias": null,
    "args": [
      {
        "kind": "Variable",
        "name": "input",
        "variableName": "input"
      }
    ],
    "concreteType": "ExportDocumentVersionPDFPayload",
    "kind": "LinkedField",
    "name": "exportDocumentVersionPDF",
    "plural": false,
    "selections": [
      {
        "alias": null,
        "args": null,
        "kind": "ScalarField",
        "name": "data",
        "storageKey": null
      }
    ],
    "storageKey": null
  }
];
return {
  "fragment": {
    "argumentDefinitions": (v0/*: any*/),
    "kind": "Fragment",
    "metadata": null,
    "name": "DocumentPreviewPageExportMutation",
    "selections": (v1/*: any*/),
    "type": "Mutation",
    "abstractKey": null
  },
  "kind": "Request",
  "operation": {
    "argumentDefinitions": (v0/*: any*/),
    "kind": "Operation",
    "name": "DocumentPreviewPageExportMutation",
    "selections": (v1/*: any*/)
  },
  "params": {
    "cacheID": "5c1883e371cd927f04cc416081723dbf",
    "id": null,
    "metadata": {},
    "name": "DocumentPreviewPageExportMutation",
    "operationKind": "mutation",
    "text": "mutation DocumentPreviewPageExportMutation(\n  $input: ExportDocumentVersionPDFInput!\n) {\n  exportDocumentVersionPDF(input: $input) {\n    data\n  }\n}\n"
  }
};
})();

(node as any).hash = "19c4977664593938c8142c59386add7d";

export default node;
