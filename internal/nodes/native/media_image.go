package native

import (
	"errors"
	"fmt"
	"strings"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/nodes"
)

func imageNode() nodes.Node {
	return define(nodes.Descriptor{
		Type: "media.image", DisplayName: "Create a picture", Category: "ai", Icon: "image", Risk: nodes.RiskWrite,
		Description: "Creates a picture from a description with one of the workspace's AI providers and keeps it in a volume.",
		Params: []nodes.ParamSpec{
			{Name: "prompt", Label: "Description", Type: nodes.TString, Required: true, Multiline: true, Default: "{{ $json.prompt }}",
				Description: "What the picture shows. Most picture models follow English best."},
			{Name: "style", Label: "Style", Type: nodes.TString, Multiline: true,
				Description: "Added before every description, so a series of pictures keeps one look."},
			{Name: "width", Label: "Width", Type: nodes.TNumber, Default: 768},
			{Name: "height", Label: "Height", Type: nodes.TNumber, Default: 1344},
			{Name: "seed", Label: "Seed", Type: nodes.TNumber, Description: "The same seed and description give a similar picture. 0 picks one at random; some models (such as NVIDIA's hosted FLUX.2 klein) take none, so leave it at 0 for them."},
			{Name: "steps", Label: "Steps", Type: nodes.TNumber, Description: "Empty uses the model's default."},
			{Name: "provider", Label: "Provider", Type: nodes.TString, NoExpr: true, Description: "Empty uses the workspace default."},
			{Name: "model", Label: "Model", Type: nodes.TString, NoExpr: true,
				Description: "Empty uses black-forest-labs/flux.2-klein-4b on NVIDIA and gpt-image-1 on OpenAI."},
			{Name: "volume", Label: "Volume", Type: nodes.TString, Required: true, Placeholder: "media", Description: "Created when it does not exist."},
			{Name: "path", Label: "File path in the volume", Type: nodes.TString, Placeholder: "pictures/cover.jpg",
				Description: "Empty names it after the execution and the item."},
			{Name: "field", Label: "Output field", Type: nodes.TString, Default: "image", NoExpr: true},
			concurrencyParam(),
		},
		AgentHints: `Needs an NVIDIA or OpenAI-compatible AI provider. Writes the picture to the volume and adds {"volume","path","fileName","mimeType","size","model"} under "field" (default "image"); the picture never enters the items. ` +
			`Put the look shared by a series in "style" and what changes in "prompt". Sizes: NVIDIA's FLUX takes multiples of 64 from 768 to 1344 (768x1344 is portrait 9:16). A media.video step reads these references as scene pictures.`,
	}, func(c nodes.Context) (nodes.Result, error) {
		pics, ok := c.LLM().(nodes.Pictures)
		if !ok || c.LLM() == nil {
			return nil, errors.New("no AI provider is configured")
		}
		provider, _ := c.String("provider", 0)
		model, _ := c.String("model", 0)
		field, _ := c.String("field", 0)
		if field == "" {
			field = "image"
		}
		out, err := perItem(c, intParam(c, "concurrency", 1), func(i int, it domain.Item) ([]domain.Item, error) {
			prompt, _ := c.String("prompt", i)
			style, _ := c.String("style", i)
			if s := strings.TrimSpace(style); s != "" {
				prompt = s + ". " + strings.TrimSpace(prompt)
			}
			w, _ := c.Number("width", i)
			h, _ := c.Number("height", i)
			seed, _ := c.Number("seed", i)
			steps, _ := c.Number("steps", i)
			volume, _ := c.String("volume", i)
			p, _ := c.String("path", i)
			pic, err := pics.Picture(c.Ctx(), nodes.PictureRequest{WorkspaceID: c.WorkspaceID(), ProviderID: provider, Model: model,
				Prompt: prompt, Width: int(w), Height: int(h), Seed: int(seed), Steps: int(steps)})
			if err != nil {
				return nil, err
			}
			if strings.TrimSpace(p) == "" {
				p = fmt.Sprintf("pictures/%s-%d%s", c.ExecutionID(), i, pictureExt(pic.MimeType))
			}
			ref, err := writeVolumeFile(c, volume, p, pic.Data, pic.MimeType)
			if err != nil {
				return nil, err
			}
			ref["model"] = pic.Model
			res := domain.Item{}
			for k, v := range it {
				res[k] = v
			}
			res[field] = ref
			return []domain.Item{res}, nil
		})
		if err != nil {
			return nil, err
		}
		return nodes.Main(out), nil
	})
}

func pictureExt(mimeType string) string {
	switch mimeType {
	case "image/png":
		return ".png"
	case "image/webp":
		return ".webp"
	case "image/gif":
		return ".gif"
	}
	return ".jpg"
}
