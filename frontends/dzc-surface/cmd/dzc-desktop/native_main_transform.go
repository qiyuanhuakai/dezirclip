package main

import (
	"context"
	"time"

	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/desktop/texttransform"
	"github.com/qiyuanhuakai/dezirclip/frontends/dzc-surface/internal/desktop/platform"
)

func (n *nativeMain) loadMenuTransforms() {
	if n.library == nil || n.session == nil || n.menuTransformsLoading || len(n.transformKinds) > 0 {
		return
	}
	n.menuTransformsLoading = true
	session := n.session
	go func() {
		ctx, cancel := context.WithTimeout(session, 4*time.Second)
		defer cancel()
		catalog, err := n.library.ToolCatalog(ctx)
		n.updateIfChanged(session, func() bool {
			n.menuTransformsLoading = false
			if err == nil {
				n.transformKinds = catalog.Transforms
			}
			if n.menuTransformsVersion != nil {
				n.menuTransformsVersion.Notify()
			}
			return false
		})
	}()
}

func (n *nativeMain) copyMenuTransform(row protocol.DesktopEntry, generation uint64, kind string) {
	protected := nativeConcealed(row)
	if !n.canOpenHistoryDialog() || n.history.Generation() != generation || protected && !n.canUseProtectedRow(row) {
		return
	}
	request, ok := texttransform.PrepareCopy(n.history.State(), row, generation, kind, protected)
	if !ok {
		return
	}
	session := n.session
	lifetime := session
	if protected {
		lifetime = n.protectedContext(row)
	}
	n.mutating, n.notice = true, ""
	ports := texttransform.CopyPorts{Write: n.library.CopyTransformed}
	if platform.NativeWayland() {
		ports.ForegroundOffer = func(ctx context.Context, params protocol.DesktopTransformCopyParams) error {
			return n.copyForeground(ctx, protocol.MethodDesktopClipboardTransformOffer, params, params.ServiceInstanceId, params.ExpectedEpoch, func() bool {
				return request.Current(n.history.State(), n.history.Generation())
			})
		}
	}
	go func() {
		err := request.Run(lifetime, ports)
		n.update(session, func() {
			n.mutating = false
			if lifetime.Err() != nil || !request.Current(n.history.State(), n.history.Generation()) {
				return
			}
			if err != nil {
				n.notice = n.text("native_transform_failed")
			} else {
				n.notice = n.text("transform_applied")
			}
		})
	}()
}
