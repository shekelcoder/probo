// Copyright (c) 2026 Probo Inc <hello@getprobo.com>.
//
// Permission to use, copy, modify, and/or distribute this software for any
// purpose with or without fee is hereby granted, provided that the above
// copyright notice and this permission notice appear in all copies.
//
// THE SOFTWARE IS PROVIDED "AS IS" AND THE AUTHOR DISCLAIMS ALL WARRANTIES WITH
// REGARD TO THIS SOFTWARE INCLUDING ALL IMPLIED WARRANTIES OF MERCHANTABILITY
// AND FITNESS. IN NO EVENT SHALL THE AUTHOR BE LIABLE FOR ANY SPECIAL, DIRECT,
// INDIRECT, OR CONSEQUENTIAL DAMAGES OR ANY DAMAGES WHATSOEVER RESULTING FROM
// LOSS OF USE, DATA OR PROFITS, WHETHER IN AN ACTION OF CONTRACT, NEGLIGENCE OR
// OTHER TORTIOUS ACTION, ARISING OUT OF OR IN CONNECTION WITH THE USE OR
// PERFORMANCE OF THIS SOFTWARE.

import { formatError } from "@probo/helpers";
import { useTranslate } from "@probo/i18n";
import { IconWarning, Spinner, useToast } from "@probo/ui";
import { useCallback, useEffect, useState } from "react";
import { useMutation } from "react-relay";
import { useOutletContext } from "react-router";
import { graphql } from "relay-runtime";

import type { DocumentPreviewPageExportMutation } from "#/__generated__/core/DocumentPreviewPageExportMutation.graphql";
import { PDFPreview } from "#/components/documents/PDFPreview";

const exportDocumentVersionMutation = graphql`
  mutation DocumentPreviewPageExportMutation(
    $input: ExportDocumentVersionPDFInput!
  ) {
    exportDocumentVersionPDF(input: $input) {
      data
    }
  }
`;

interface DocumentPreviewPageContext {
  currentVersionId: string;
  currentVersionTitle: string;
  versionChangedAt: number;
}

export default function DocumentPreviewPage() {
  const { __ } = useTranslate();
  const { toast } = useToast();
  const { currentVersionId, currentVersionTitle, versionChangedAt }
    = useOutletContext<DocumentPreviewPageContext>();
  const [pdfPreview, setPdfPreview] = useState<{
    versionId: string;
    url: string;
  } | null>(null);
  const [previewError, setPreviewError] = useState<{
    versionId: string;
    message: string;
  } | null>(null);
  const [exportDocumentVersion, isExporting]
    = useMutation<DocumentPreviewPageExportMutation>(
      exportDocumentVersionMutation,
    );

  const loadPreview = useCallback(() => {
    exportDocumentVersion({
      variables: {
        input: {
          documentVersionId: currentVersionId,
          withWatermark: false,
          withSignatures: false,
        },
      },
      onCompleted(data, errors) {
        if (errors?.length) {
          const message = formatError(
            __("Failed to generate document preview"),
            errors,
          );
          setPreviewError({ versionId: currentVersionId, message });
          toast({
            title: __("Error"),
            description: message,
            variant: "error",
          });
          return;
        }

        if (data.exportDocumentVersionPDF?.data) {
          setPreviewError(null);
          setPdfPreview({
            versionId: currentVersionId,
            url: data.exportDocumentVersionPDF.data,
          });
        }
      },
      onError(error) {
        setPreviewError({
          versionId: currentVersionId,
          message: error.message,
        });
        toast({
          title: __("Error"),
          description: error.message,
          variant: "error",
        });
      },
    });
  }, [__, currentVersionId, exportDocumentVersion, toast]);

  useEffect(() => {
    loadPreview();
  }, [loadPreview, versionChangedAt]);

  const pdfUrl = pdfPreview?.versionId === currentVersionId
    ? pdfPreview.url
    : null;
  const errorMessage = previewError?.versionId === currentVersionId
    ? previewError.message
    : null;

  if (isExporting || !pdfUrl) {
    return (
      <div className="h-[70vh] grid place-items-center bg-subtle border border-border-solid rounded">
        {errorMessage
          ? (
              <div className="flex flex-col items-center gap-2 text-txt-secondary">
                <IconWarning size={20} />
                <p>{errorMessage}</p>
              </div>
            )
          : <Spinner />}
      </div>
    );
  }

  return (
    <div className="h-[70vh] overflow-hidden border border-border-solid rounded">
      <PDFPreview src={pdfUrl} name={`${currentVersionTitle}.pdf`} />
    </div>
  );
}
