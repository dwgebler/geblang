package runtime

import "testing"

func ownerGenerator(body func(pipe *GeneratorPipe)) *Generator {
	pipe := NewGeneratorPipe()
	return pipe.Generator(func() {
		go func() {
			_, err := pipe.Run(func() (Value, error) {
				body(pipe)
				return Null{}, nil
			})
			pipe.Finish(err)
		}()
	}, func(err error) error { return err })
}

func TestGenerator_StartedInATask_IdentifiesOnlyTheBodysGoroutine(t *testing.T) {
	var looked int64

	_, err := RunAsTask(NewTask(), func() (Value, error) {
		before := GoroutineLookups()
		for range 10 {
			generator := ownerGenerator(func(pipe *GeneratorPipe) { pipe.Yield(NewInt64(1)) })
			for ok := true; ok; {
				_, ok, _ = generator.Next()
			}
		}
		looked = GoroutineLookups() - before
		return Null{}, nil
	})

	if err != nil || looked != 10 {
		t.Fatalf("10 generators made %d lookups, %v; want one each", looked, err)
	}
}

func TestOwningTask_GeneratorContinuedByAnotherTask_KeepsTheFirstAnswer(t *testing.T) {
	var owners, current []*Task
	generator := ownerGenerator(func(pipe *GeneratorPipe) {
		for range 2 {
			owners, current = append(owners, OwningTask()), append(current, CurrentTask())
			pipe.Yield(NewInt64(1))
		}
	})
	first, second := NewTask(), NewTask()
	step := func() (Value, error) { value, _, err := generator.Next(); return value, err }

	_, _ = RunAsTask(first, step)
	_, _ = RunAsTask(second, step)

	if len(owners) != 2 || owners[0] != first || owners[1] != first {
		t.Fatalf("owners %v, want %p twice", owners, first)
	}
	if current[0] != first || current[1] != second {
		t.Fatalf("current tasks %v, want %p then %p", current, first, second)
	}
}

func TestOwningTask_NestedGenerators_AnswerWithTheOuterTask(t *testing.T) {
	var owner *Task
	inner := ownerGenerator(func(pipe *GeneratorPipe) {
		pipe.Yield(NewInt64(1))
		owner = OwningTask()
	})
	outer := ownerGenerator(func(pipe *GeneratorPipe) {
		for ok := true; ok; {
			_, ok, _ = inner.Next()
		}
	})
	task := NewTask()

	_, err := RunAsTask(task, func() (Value, error) { _, _, err := outer.Next(); return Null{}, err })

	if err != nil || owner != task {
		t.Fatalf("owner %p, %v; want %p", owner, err, task)
	}
}

func TestOwningTask_NestedGeneratorStartedAfterTheTaskEnded_AnswersWithThatTask(t *testing.T) {
	var owner *Task
	inner := ownerGenerator(func(pipe *GeneratorPipe) { owner = OwningTask() })
	outer := ownerGenerator(func(pipe *GeneratorPipe) {
		OwningTask()
		pipe.Yield(NewInt64(1))
		_, _, _ = inner.Next()
	})
	task := NewTask()
	_, _ = RunAsTask(task, func() (Value, error) { value, _, err := outer.Next(); return value, err })

	_, _, err := outer.Next()

	if err != nil || owner != task {
		t.Fatalf("owner %p, %v; want %p", owner, err, task)
	}
}
